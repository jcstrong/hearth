package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// Where a snapshot comes from.
const (
	// SnapshotOriginAuto is a snapshot the debounce loop took once the home
	// screen had stopped changing.
	SnapshotOriginAuto = "auto"
	// SnapshotOriginPreRestore is the state a restore replaced, kept so that
	// the restore itself can be undone.
	SnapshotOriginPreRestore = "pre-restore"
)

// MaxSnapshots is how many snapshots are kept. A new one makes the snapshot
// that was current longest ago give way; none is dropped for being old while
// there is room.
const MaxSnapshots = 10

// How the debounce loop is timed: how often it looks, and how long the home
// screen has to be left alone after its last change before a snapshot is taken.
const (
	SnapshotEvery = 15 * time.Second
	SnapshotQuiet = 10 * time.Minute
)

// SnapshotState is everything a snapshot keeps and a restore writes back: the
// layouts as they were shown, the theme, the custom palettes, the name and the
// favicon, and how each app looks. Urls, widget and integration declarations
// are left out on purpose, so a restore never rolls an app's declarations back
// to an older version.
type SnapshotState struct {
	Layouts  []snapshotLayout  `json:"layouts"`
	Theme    uikit.ThemeParams `json:"theme"`
	Palettes []uikit.Palette   `json:"palettes"`
	Settings snapshotSettings  `json:"settings"`
	Apps     []snapshotApp     `json:"apps"`
}

// snapshotLayout is one layout as it was shown. Stored is false for a layout
// that was never saved and followed its source; restoring it drops the stored
// row again instead of freezing what it showed that day.
type snapshotLayout struct {
	ID     LayoutID     `json:"id"`
	Stored bool         `json:"stored"`
	Items  []uikit.Item `json:"items"`
	Hidden []string     `json:"hidden"`
}

type snapshotSettings struct {
	DisplayName string `json:"display_name"`
	Favicon     string `json:"favicon"`
}

// snapshotApp is the look of one app: the three fields a restore writes back.
type snapshotApp struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Icon        IconDef `json:"icon"`
	Description string  `json:"description"`
}

// Snapshot is one entry of the snapshot list.
type Snapshot struct {
	ID        string `json:"id"`
	Hash      string `json:"hash"`
	Summary   string `json:"summary"`
	Origin    string `json:"origin"`
	CreatedAt int64  `json:"created_at"` // milliseconds
	UpdatedAt int64  `json:"updated_at"` // milliseconds; when this state was last current
	// Current says the home screen is exactly this snapshot right now.
	Current bool `json:"current"`
}

// SnapshotDetail is one snapshot with its state and the tokens it is drawn with.
type SnapshotDetail struct {
	Snapshot
	State  SnapshotState `json:"state"`
	Tokens ThemeTokens   `json:"tokens"`
}

// SnapshotRestore says what restoring a snapshot did.
type SnapshotRestore struct {
	// Snapshot is the restored one as the list shows it now.
	Snapshot Snapshot `json:"snapshot"`
	// PreRestore is the state the restore replaced, kept as a snapshot.
	PreRestore Snapshot `json:"pre_restore"`
	// Changes holds one entry per target that differed, in the order they
	// were written.
	Changes []Change `json:"changes"`
}

// filled makes sure an empty list is written as [] and never as null, so the
// hashed JSON of a state does not depend on how the state was built.
func filled[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (st *SnapshotState) normalize() {
	st.Layouts = filled(st.Layouts)
	st.Palettes = filled(st.Palettes)
	st.Apps = filled(st.Apps)
	for i := range st.Layouts {
		st.Layouts[i].Items = filled(st.Layouts[i].Items)
		st.Layouts[i].Hidden = filled(st.Layouts[i].Hidden)
	}
}

// encode is the normalized JSON of a state: fields in a fixed order, lists
// never null, no whitespace.
func (st SnapshotState) encode() ([]byte, error) {
	st.normalize()
	b, err := json.Marshal(st)
	if err != nil {
		return nil, herr.Wrap(err, "internal", "the snapshot state is not JSON-encodable", "report this issue")
	}
	return b, nil
}

// stateHash is the digest the snapshot table is deduplicated by.
func stateHash(encoded []byte) string {
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// decorationState reads what a snapshot keeps, straight from the store.
func (s *UIService) decorationState(ctx context.Context, r store.Reads) (SnapshotState, error) {
	apps, err := r.ListApps(ctx)
	if err != nil {
		return SnapshotState{}, storeErr(err, "failed to list apps")
	}
	st := SnapshotState{
		Palettes: []uikit.Palette{},
		Apps:     make([]snapshotApp, 0, len(apps)),
		Layouts:  make([]snapshotLayout, 0, len(layoutIDs)),
	}
	for _, id := range layoutIDs {
		l, err := s.effective(ctx, r, id, apps)
		if err != nil {
			return SnapshotState{}, err
		}
		_, err = r.GetLayout(ctx, string(id))
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return SnapshotState{}, storeErr(err, "failed to read layout")
		}
		st.Layouts = append(st.Layouts, snapshotLayout{ID: id, Stored: err == nil, Items: l.Items, Hidden: l.Hidden})
	}
	if st.Theme, _, err = s.storedTheme(ctx, r); err != nil {
		return SnapshotState{}, err
	}
	_, custom, err := s.customPalettes(ctx, r)
	if err != nil {
		return SnapshotState{}, err
	}
	st.Palettes = filled(custom)
	if v, ok, err := readSetting(ctx, r, settingDisplayName); err != nil {
		return SnapshotState{}, err
	} else if ok {
		st.Settings.DisplayName = strings.TrimSpace(v)
	}
	if v, ok, err := readSetting(ctx, r, settingFavicon); err != nil {
		return SnapshotState{}, err
	} else if ok {
		st.Settings.Favicon = v
	}
	defs, err := r.AppIconDefs(ctx)
	if err != nil {
		return SnapshotState{}, storeErr(err, "failed to read icon definitions")
	}
	for _, a := range apps {
		def, err := parseIconDef(defs[a.ID])
		if err != nil {
			return SnapshotState{}, err
		}
		st.Apps = append(st.Apps, snapshotApp{ID: a.ID, Name: a.Name, Icon: def, Description: a.Description})
	}
	return st, nil
}

// snapshotSummary describes a state in one line: its palette, how many blocks
// the desktop board has, and how many apps there are.
func snapshotSummary(st SnapshotState) string {
	names := map[string]string{}
	for _, p := range uikit.BuiltinPalettes() {
		names[p.ID] = p.Name
	}
	for _, p := range st.Palettes {
		names[p.ID] = p.Name
	}
	board := LayoutDesktopHorizontal
	if st.Theme.Flow == "vertical" {
		board = LayoutDesktopVertical
	}
	blocks := 0
	for _, l := range st.Layouts {
		if l.ID == board {
			blocks = len(l.Items)
		}
	}
	return i18n.T(i18n.DefaultLocale, "snapshot.summary", nameOf(names, st.Theme.Scheme), blocks, len(st.Apps))
}

// putSnapshot stores st as a snapshot taken at `at` (milliseconds) and keeps
// the table within MaxSnapshots. A state that is already a snapshot is not
// written twice: that snapshot's updated_at moves to `at` instead. The row
// returned is what is stored now.
func (s *UIService) putSnapshot(ctx context.Context, tx *store.Tx, st SnapshotState, origin string, at int64) (store.SnapshotRow, error) {
	raw, err := st.encode()
	if err != nil {
		return store.SnapshotRow{}, err
	}
	row, inserted, err := tx.PutSnapshot(ctx, store.SnapshotRow{
		ID: newSnapshotID(), Hash: stateHash(raw), State: string(raw), Summary: snapshotSummary(st),
		Origin: origin, CreatedAt: at, UpdatedAt: at,
	})
	if err != nil {
		return store.SnapshotRow{}, storeErr(err, "failed to save the snapshot")
	}
	if inserted {
		if err := tx.TrimSnapshots(ctx, MaxSnapshots); err != nil {
			return store.SnapshotRow{}, storeErr(err, "failed to trim the snapshots")
		}
	}
	return row, nil
}

// newSnapshotID returns "snp_" plus 10 base32 characters.
func newSnapshotID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return "snp_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:]))
}

func snapshotNotFound(id string) error {
	return herr.New("snapshot_not_found", "no snapshot with id "+id, "GET /api/snapshots lists the snapshots")
}

func snapshotCorrupted(err error) error {
	return herr.Wrap(err, "store_error", "a snapshot does not decode", "report this issue")
}

func publicSnapshot(row store.SnapshotRow, current string) Snapshot {
	return Snapshot{ID: row.ID, Hash: row.Hash, Summary: row.Summary, Origin: row.Origin,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, Current: row.Hash == current}
}

// currentStateHash is the hash of the home screen as it is right now.
func (s *UIService) currentStateHash(ctx context.Context, r store.Reads) (string, error) {
	st, err := s.decorationState(ctx, r)
	if err != nil {
		return "", err
	}
	raw, err := st.encode()
	if err != nil {
		return "", err
	}
	return stateHash(raw), nil
}

func (s *UIService) snapshotList(ctx context.Context, r store.Reads, current string) ([]Snapshot, error) {
	rows, err := r.ListSnapshots(ctx)
	if err != nil {
		return nil, storeErr(err, "failed to list snapshots")
	}
	out := make([]Snapshot, 0, len(rows))
	for _, row := range rows {
		out = append(out, publicSnapshot(row, current))
	}
	return out, nil
}

// Snapshots lists the snapshots, the one that was current last first, and
// marks the one the home screen equals now.
func (s *UIService) Snapshots(ctx context.Context) ([]Snapshot, error) {
	r := s.d.Store.Reads()
	current, err := s.currentStateHash(ctx, r)
	if err != nil {
		return nil, err
	}
	return s.snapshotList(ctx, r, current)
}

// snapshotTokens builds the tokens of a snapshot's theme with the palettes the
// snapshot itself holds, so a palette deleted since still draws.
func snapshotTokens(st SnapshotState) (ThemeTokens, error) {
	set := paletteSet{}
	for _, p := range st.Palettes {
		set[p.ID] = p
	}
	tokens, err := tokensOfAllModes(st.Theme, set)
	if err != nil {
		return ThemeTokens{}, snapshotCorrupted(err)
	}
	return tokens, nil
}

// Snapshot returns one snapshot with its state and tokens.
func (s *UIService) Snapshot(ctx context.Context, id string) (SnapshotDetail, error) {
	r := s.d.Store.Reads()
	row, err := r.GetSnapshot(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return SnapshotDetail{}, snapshotNotFound(id)
	}
	if err != nil {
		return SnapshotDetail{}, storeErr(err, "failed to read the snapshot")
	}
	var st SnapshotState
	if err := json.Unmarshal([]byte(row.State), &st); err != nil {
		return SnapshotDetail{}, snapshotCorrupted(err)
	}
	current, err := s.currentStateHash(ctx, r)
	if err != nil {
		return SnapshotDetail{}, err
	}
	tokens, err := snapshotTokens(st)
	if err != nil {
		return SnapshotDetail{}, err
	}
	return SnapshotDetail{Snapshot: publicSnapshot(row, current), State: st, Tokens: tokens}, nil
}

// ---- taking snapshots automatically -----------------------------------------

// Snapshotter keeps the automatic snapshots of the running server. Every
// `every` it looks whether a change that reshapes the home screen came in
// since its last decision; once the newest of them is `quiet` old, it stores
// the state, unless a snapshot with that content is already the newest one.
// It goes by the change log, so a restart picks up where the last process
// stopped and the writes of the CLI and `hearth mcp` count as well.
type Snapshotter struct {
	ui    *UIService
	every time.Duration
	quiet time.Duration

	// seq is the newest reshaping change the loop has decided on. Until the
	// first decision every tick looks, which is what carries a restart over.
	seq    int64
	primed bool
}

// NewSnapshotter builds one; every 0 means SnapshotEvery, quiet 0 SnapshotQuiet.
func NewSnapshotter(ui *UIService, every, quiet time.Duration) *Snapshotter {
	if every <= 0 {
		every = SnapshotEvery
	}
	if quiet <= 0 {
		quiet = SnapshotQuiet
	}
	return &Snapshotter{ui: ui, every: every, quiet: quiet}
}

// Run takes snapshots until ctx ends. A failed tick is logged and retried on
// the next one.
func (sn *Snapshotter) Run(ctx context.Context) error {
	t := time.NewTicker(sn.every)
	defer t.Stop()
	for {
		if err := sn.check(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("snapshotter tick failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// check is one tick: it looks at the change log and, when a decision is due,
// asks captureIfQuiet for one.
func (sn *Snapshotter) check(ctx context.Context) error {
	seq, lastAt, err := sn.ui.d.Store.Reads().DecorationChangeStamp(ctx)
	if err != nil {
		return storeErr(err, "failed to read the change log")
	}
	// Without a reshaping change there is nothing to keep.
	if seq == 0 || (sn.primed && seq == sn.seq) {
		return nil
	}
	// Still being changed: looked at again on a later tick, without taking the write lock.
	if sn.ui.d.Now().UnixMilli()-lastAt < sn.quiet.Milliseconds() {
		return nil
	}
	decided, err := sn.ui.captureIfQuiet(ctx, seq, sn.quiet)
	if err != nil {
		return err
	}
	if decided {
		sn.seq, sn.primed = seq, true
	}
	return nil
}

// captureIfQuiet stores the home screen as an automatic snapshot when the
// newest reshaping change is still seq and is quiet old. decided says whether
// this call settled seq: a change that arrived in between leaves it to a later
// tick, so the quiet period starts over.
func (s *UIService) captureIfQuiet(ctx context.Context, seq int64, quiet time.Duration) (decided bool, err error) {
	err = s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		// Read again under the write lock: nothing changes until this ends.
		cur, lastAt, err := tx.DecorationChangeStamp(ctx)
		if err != nil {
			return storeErr(err, "failed to read the change log")
		}
		if cur != seq {
			return nil
		}
		if s.d.Now().UnixMilli()-lastAt < quiet.Milliseconds() {
			return nil
		}
		st, err := s.decorationState(ctx, tx.Reads)
		if err != nil {
			return err
		}
		raw, err := st.encode()
		if err != nil {
			return err
		}
		hash := stateHash(raw)
		rows, err := tx.ListSnapshots(ctx)
		if err != nil {
			return storeErr(err, "failed to list snapshots")
		}
		decided = true
		if len(rows) > 0 && rows[0].Hash == hash {
			return nil // the newest snapshot already holds this state
		}
		_, err = s.putSnapshot(ctx, tx, st, SnapshotOriginAuto, s.d.Now().UnixMilli())
		return err
	})
	if err != nil {
		return false, wrapTx(err)
	}
	return decided, nil
}

// ---- restoring ---------------------------------------------------------------

// restoreStep is one target a restore writes back.
type restoreStep struct {
	kind, target, summary string
	// want is the snapshot restoreSnapshot writes; nil means "did not exist".
	want *string
	// mirror is for a layout that only followed its source when the snapshot
	// was taken: its stored row is dropped instead of content being written.
	mirror bool
}

// sameJSON reports whether two values encode to the same JSON, which is the
// equality that counts for types holding pointers (a palette's accent).
func sameJSON(a, b any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(x) == string(y)
}

// keepExisting drops the blocks of apps that are gone since the snapshot.
func keepExisting(items []uikit.Item, exists map[string]bool) []uikit.Item {
	out := make([]uikit.Item, 0, len(items))
	for _, it := range items {
		if it.Kind == uikit.KindApp && !exists[it.AppID] {
			continue
		}
		out = append(out, it)
	}
	return out
}

// restorePlan works out what has to change to get from cur to want, as steps
// in an order that keeps every state in between valid: the palettes the theme
// may point at come back first, the theme follows, and only then can palettes
// the theme used until now go. Layouts come in display order, so one that
// follows its source is dealt with after the source.
func (s *UIService) restorePlan(ctx context.Context, tx *store.Tx, cur, want SnapshotState) ([]restoreStep, error) {
	loc := resolveLocale(ctx, tx.Reads)
	steps := []restoreStep{}
	curPalettes := map[string]uikit.Palette{}
	for _, p := range cur.Palettes {
		curPalettes[p.ID] = p
	}
	for _, p := range want.Palettes {
		if sameJSON(curPalettes[p.ID], p) {
			continue
		}
		pName := p.Name
		if p.Builtin {
			pName = i18n.T(loc, "palette."+p.ID)
		}
		steps = append(steps, restoreStep{kind: "palette", target: "palette:" + p.ID,
			summary: i18n.T(loc, "snapshot.restore.palette", pName), want: snap(p)})
	}
	if cur.Theme != want.Theme {
		steps = append(steps, restoreStep{kind: "theme", target: "theme", summary: i18n.T(loc, "snapshot.restore.theme"), want: snap(want.Theme)})
	}
	inSnapshot := map[string]bool{}
	for _, p := range want.Palettes {
		inSnapshot[p.ID] = true
	}
	for _, p := range cur.Palettes {
		if inSnapshot[p.ID] {
			continue
		}
		steps = append(steps, restoreStep{kind: "palette", target: "palette:" + p.ID, summary: i18n.T(loc, "snapshot.restore.delPalette", p.Name)})
	}

	apps, err := tx.ListApps(ctx)
	if err != nil {
		return nil, storeErr(err, "failed to list apps")
	}
	exists := make(map[string]bool, len(apps))
	for _, a := range apps {
		exists[a.ID] = true
	}
	wantLayouts := map[LayoutID]snapshotLayout{}
	for _, l := range want.Layouts {
		wantLayouts[l.ID] = l
	}
	for _, c := range cur.Layouts {
		w, ok := wantLayouts[c.ID]
		if !ok {
			continue
		}
		layoutLabel := i18n.T(loc, "layout.label."+string(c.ID))
		target := "layout:" + string(c.ID)
		if !w.Stored {
			// The layout followed its source then. A row of its own only gets
			// in the way of that now; dropping it is all a restore does.
			if c.Stored {
				steps = append(steps, restoreStep{kind: "layout", target: target,
					summary: i18n.T(loc, "snapshot.restore.layoutMirror", layoutLabel), mirror: true})
			}
			continue
		}
		// Blocks of apps that are gone since are not written back.
		items := keepExisting(w.Items, exists)
		hidden := slices.DeleteFunc(slices.Clone(w.Hidden), func(id string) bool { return !exists[id] })
		// A layout that follows its source now gets a row of its own again, so
		// the home screen ends up exactly as it was. One that has a row already
		// is only rewritten when the board would look different.
		shownItems, shownHidden := normalizeLayout(items, hidden, apps)
		if c.Stored && slices.Equal(c.Items, shownItems) && slices.Equal(c.Hidden, shownHidden) {
			continue
		}
		steps = append(steps, restoreStep{kind: "layout", target: target, summary: i18n.T(loc, "snapshot.restore.layout", layoutLabel),
			want: layoutSnapshot(items, hidden)})
	}

	curApps := map[string]snapshotApp{}
	for _, a := range cur.Apps {
		curApps[a.ID] = a
	}
	for _, w := range want.Apps {
		c, ok := curApps[w.ID]
		if !ok || c == w {
			continue // an app that is gone since is left out
		}
		steps = append(steps, restoreStep{kind: "app", target: "app:" + w.ID, summary: i18n.T(loc, "snapshot.restore.app", w.Name),
			want: snap(appSnapFields{Name: &w.Name, Icon: &w.Icon, Description: &w.Description})})
	}

	if cur.Settings != want.Settings {
		name, favicon := want.Settings.DisplayName, want.Settings.Favicon
		steps = append(steps, restoreStep{kind: "settings", target: "settings", summary: i18n.T(loc, "snapshot.restore.settings"),
			want: snap(settingsSnapFields{DisplayName: &name, Favicon: &favicon})})
	}
	return steps, nil
}

// applyRestoreStep writes one step and records it as a change, the way a
// revert does: the target's state before and after, in the shape the change
// log uses for that target.
func (s *UIService) applyRestoreStep(ctx context.Context, tx *store.Tx, a Actor, st restoreStep) (Change, error) {
	before, err := s.currentSnapshot(ctx, tx, st.target)
	if err != nil {
		return Change{}, err
	}
	if st.mirror {
		_, id := splitTarget(st.target)
		if err := tx.DeleteLayout(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
			return Change{}, storeErr(err, "failed to drop the stored layout")
		}
	} else if err := s.restoreSnapshot(ctx, tx, a, st.target, st.want); err != nil {
		return Change{}, err
	}
	after, err := s.currentSnapshot(ctx, tx, st.target)
	if err != nil {
		return Change{}, err
	}
	// A layout that only regains a row of its own shows the same board before
	// and after. The record stands anyway: from now on the layout no longer
	// follows its source.
	newID, err := s.insertChange(ctx, tx, a, change{
		kind: st.kind, target: st.target, summary: st.summary, before: before, after: after,
	})
	if err != nil {
		return Change{}, err
	}
	row, err := tx.GetChange(ctx, newID)
	if err != nil {
		return Change{}, storeErr(err, "failed to read the new change")
	}
	return publicChange(row), nil
}

// RestoreSnapshot puts the home screen back to a snapshot. The state it
// replaces is kept as a snapshot first, so the restore itself can be undone.
// Every target that differs is written through the code a single-step revert
// uses and gets its own change record, so the change log, the SSE events and
// reverting one of these changes work as for any other write.
func (s *UIService) RestoreSnapshot(ctx context.Context, a Actor, id string) (WriteResult[SnapshotRestore], error) {
	var zero WriteResult[SnapshotRestore]
	if err := a.validate(); err != nil {
		return zero, err
	}
	var res WriteResult[SnapshotRestore]
	err := s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		row, err := tx.GetSnapshot(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return snapshotNotFound(id)
		}
		if err != nil {
			return storeErr(err, "failed to read the snapshot")
		}
		var want SnapshotState
		if err := json.Unmarshal([]byte(row.State), &want); err != nil {
			return snapshotCorrupted(err)
		}
		want.normalize()

		// Keep what is about to be replaced before anything is touched.
		cur, err := s.decorationState(ctx, tx.Reads)
		if err != nil {
			return err
		}
		at := s.d.Now().UnixMilli()
		pre, err := s.putSnapshot(ctx, tx, cur, SnapshotOriginPreRestore, at)
		if err != nil {
			return err
		}

		plan, err := s.restorePlan(ctx, tx, cur, want)
		if err != nil {
			return err
		}
		changes := make([]Change, 0, len(plan))
		for _, step := range plan {
			c, err := s.applyRestoreStep(ctx, tx, a, step)
			if err != nil {
				return err
			}
			changes = append(changes, c)
		}

		after, err := s.decorationState(ctx, tx.Reads)
		if err != nil {
			return err
		}
		raw, err := after.encode()
		if err != nil {
			return err
		}
		hash := stateHash(raw)
		// The restored snapshot is current again from now on. It became so
		// after the one it replaced stopped being, so it is stamped later and
		// leads the list. Keeping the pre-restore snapshot may have evicted it
		// when the table was full; then it is written back as what it was.
		if hash == row.Hash {
			later := max(at+1, s.d.Now().UnixMilli())
			switch err := tx.TouchSnapshot(ctx, row.ID, later); {
			case err == nil:
			case errors.Is(err, store.ErrNotFound):
				if _, err := s.putSnapshot(ctx, tx, after, row.Origin, later); err != nil {
					return err
				}
			default:
				return storeErr(err, "failed to touch the snapshot")
			}
		}
		list, err := s.snapshotList(ctx, tx.Reads, hash)
		if err != nil {
			return err
		}
		out := SnapshotRestore{
			Snapshot:   publicSnapshot(row, hash),
			PreRestore: publicSnapshot(pre, hash),
			Changes:    changes,
		}
		for _, sn := range list {
			if sn.Hash == row.Hash {
				out.Snapshot = sn
				break
			}
		}
		res = newResult(false, "", nil, out)
		return nil
	})
	if err != nil {
		return zero, wrapTx(err)
	}
	return res, nil
}
