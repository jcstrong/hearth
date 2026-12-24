package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/jcstrong/hearth/internal/builtin"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// Layout is the effective layout the front end draws (batch plan §3.5, §3.8).
type Layout struct {
	ID         LayoutID          `json:"id"`
	Device     string            `json:"device"` // desktop | phone
	Flow       string            `json:"flow"`   // horizontal | vertical
	Version    int               `json:"version"`
	Grid       uikit.Grid        `json:"grid"`
	Items      []uikit.Item      `json:"items"`
	Hidden     []string          `json:"hidden"`
	Placements []uikit.Placement `json:"placements"`
}

// SaveLayoutReq is the whole-layout save the front end sends after editing.
type SaveLayoutReq struct {
	BaseVersion int          `json:"base_version"`
	Items       []uikit.Item `json:"items"`
	Hidden      []string     `json:"hidden"`
}

// LayoutOp is one step edit (batch plan §3.5). Index is 0-based into the list
// without the moved block.
type LayoutOp struct {
	Op       string     `json:"op"` // place | resize | remove | restore | add_spacer | arrange | copy_from
	AppID    string     `json:"app_id,omitempty"`
	Key      string     `json:"key,omitempty"`
	Size     uikit.Size `json:"size,omitempty"`
	Index    *int       `json:"index,omitempty"`
	Before   string     `json:"before,omitempty"` // app id or item key
	After    string     `json:"after,omitempty"`
	At       *[2]int    `json:"at,omitempty"`
	BandRows int        `json:"band_rows,omitempty"`
	Mode     string     `json:"mode,omitempty"`
	From     LayoutID   `json:"from,omitempty"`
	// NewInstance always adds another block of the app instead of moving its
	// first instance.
	NewInstance bool `json:"new_instance,omitempty"`
}

// layoutSnap is the before / after snapshot of a layout target.
type layoutSnap struct {
	Items  []uikit.Item `json:"items"`
	Hidden []string     `json:"hidden"`
}

var spacerKeyRe = regexp.MustCompile(`^spacer:[A-Za-z0-9_-]{1,16}$`)

// Layout returns the effective layout.
func (s *UIService) Layout(ctx context.Context, id LayoutID) (Layout, error) {
	if _, err := layoutInfoOf(id); err != nil {
		return Layout{}, err
	}
	r := s.d.Store.Reads()
	apps, err := r.ListApps(ctx)
	if err != nil {
		return Layout{}, storeErr(err, "failed to list apps")
	}
	return s.effective(ctx, r, id, apps)
}

// effective implements batch plan §3.8: read the stored layout (or generate it),
// drop apps that no longer exist, append new apps as icons.
func (s *UIService) effective(ctx context.Context, r store.Reads, id LayoutID, apps []App) (Layout, error) {
	info, err := layoutInfoOf(id)
	if err != nil {
		return Layout{}, err
	}
	var (
		items   []uikit.Item
		hidden  []string
		version int
	)
	row, err := r.GetLayout(ctx, string(id))
	switch {
	case err == nil:
		if err := json.Unmarshal([]byte(row.Items), &items); err != nil {
			return Layout{}, herr.Wrap(err, "store_error", "stored layout items are corrupted", "restore hearth.db from a backup, or save the layout again")
		}
		if err := json.Unmarshal([]byte(row.Hidden), &hidden); err != nil {
			return Layout{}, herr.Wrap(err, "store_error", "stored layout hidden list is corrupted", "restore hearth.db from a backup, or save the layout again")
		}
		version = row.Version
	case errors.Is(err, store.ErrNotFound):
		items, hidden, err = s.generate(ctx, r, id, apps)
		if err != nil {
			return Layout{}, err
		}
	default:
		return Layout{}, storeErr(err, "failed to read layout")
	}
	items, hidden = normalizeLayout(items, hidden, apps)
	if id == LayoutDesktopHorizontal {
		if params, terr := s.themeParams(ctx, r); terr == nil && params.BandRows >= 4 && params.BandRows <= 8 {
			info.Grid.BandRows = params.BandRows
		}
	}
	return buildLayout(id, info, version, items, hidden), nil
}

// generate makes the starting point of a layout that was never saved.
func (s *UIService) generate(ctx context.Context, r store.Reads, id LayoutID, apps []App) ([]uikit.Item, []string, error) {
	var from LayoutID
	switch id {
	case LayoutDesktopHorizontal:
		return defaultHorizontalItems(apps), nil, nil
	case LayoutDesktopVertical:
		from = LayoutDesktopHorizontal
	case LayoutPhoneVertical, LayoutPhoneHorizontal:
		// Both phone layouts start from the desktop layout the flow setting
		// shows, with xl brought down to l.
		params, err := s.themeParams(ctx, r)
		if err != nil {
			return nil, nil, err
		}
		from = LayoutDesktopHorizontal
		if params.Flow == "vertical" {
			from = LayoutDesktopVertical
		}
	}
	src, err := s.effective(ctx, r, from, apps)
	if err != nil {
		return nil, nil, err
	}
	target, err := layoutInfoOf(id)
	if err != nil {
		return nil, nil, err
	}
	return uikit.CopyForDevice(src.Items, target.Phone), slices.Clone(src.Hidden), nil
}

// defaultHorizontalItems seeds a never-saved home screen with the official
// machine status (L) and containers (M) cards, in that order.
func defaultHorizontalItems(apps []App) []uikit.Item {
	has := make(map[string]bool, len(apps))
	for _, a := range apps {
		if appKind(a) == "builtin" {
			has[a.ID] = true
		}
	}
	var items []uikit.Item
	if has[builtin.SystemID] {
		items = append(items, uikit.Item{Key: uikit.AppKey(builtin.SystemID), Kind: uikit.KindApp, AppID: builtin.SystemID, Size: uikit.SizeL})
	}
	if has[builtin.ContainersID] {
		items = append(items, uikit.Item{Key: uikit.AppKey(builtin.ContainersID), Kind: uikit.KindApp, AppID: builtin.ContainersID, Size: uikit.SizeM})
	}
	return items
}

// normalizeLayout drops items of apps that no longer exist (and duplicates),
// keeps hidden only for existing apps that are not in items, and appends apps
// that are in neither as icons, oldest first (apps arrive sorted by created_at).
func normalizeLayout(items []uikit.Item, hidden []string, apps []App) ([]uikit.Item, []string) {
	exists := make(map[string]bool, len(apps))
	for _, a := range apps {
		exists[a.ID] = true
	}
	out := make([]uikit.Item, 0, len(items)+len(apps))
	seen := map[string]bool{}
	inItems := map[string]bool{}
	for _, it := range items {
		if seen[it.Key] {
			continue
		}
		if it.Kind == uikit.KindApp {
			if !exists[it.AppID] {
				continue
			}
			inItems[it.AppID] = true
		}
		if !it.Size.Valid() {
			it.Size = uikit.SizeIcon
		}
		seen[it.Key] = true
		out = append(out, it)
	}
	hid := []string{}
	inHidden := map[string]bool{}
	for _, id := range hidden {
		if exists[id] && !inItems[id] && !inHidden[id] {
			inHidden[id] = true
			hid = append(hid, id)
		}
	}
	for _, a := range apps {
		if inItems[a.ID] || inHidden[a.ID] {
			continue
		}
		// An app that appeared since the layout was saved goes on the screen
		// by itself, so the user finds it. An official app does not: it waits
		// under「添加应用」until the user puts it there, on a new store and on
		// an old one alike.
		if appKind(a) == "builtin" {
			hid = append(hid, a.ID)
			continue
		}
		out = append(out, uikit.Item{Key: uikit.AppKey(a.ID), Kind: uikit.KindApp, AppID: a.ID, Size: uikit.SizeIcon})
	}
	return out, hid
}

func buildLayout(id LayoutID, info layoutInfo, version int, items []uikit.Item, hidden []string) Layout {
	if items == nil {
		items = []uikit.Item{}
	}
	if hidden == nil {
		hidden = []string{}
	}
	placements := uikit.Pack(items, info.Grid, info.Phone)
	if placements == nil {
		placements = []uikit.Placement{}
	}
	return Layout{ID: id, Device: info.Device, Flow: info.Flow, Version: version, Grid: info.Grid,
		Items: items, Hidden: hidden, Placements: placements}
}

func layoutSnapshot(items []uikit.Item, hidden []string) *string {
	if items == nil {
		items = []uikit.Item{}
	}
	if hidden == nil {
		hidden = []string{}
	}
	return snap(layoutSnap{Items: items, Hidden: hidden})
}

// layoutEdit is what an edit function returns.
type layoutEdit struct {
	items    []uikit.Item
	hidden   []string
	summary  string
	warnings []string
	// noChangeNote replaces the generic "nothing changed" warning when the
	// edit finds the target already in the state it would produce, so the
	// caller learns why there was nothing to do.
	noChangeNote string
}

// editLayout is the shared write path of SaveLayout and LayoutOp.
func (s *UIService) editLayout(ctx context.Context, a Actor, id LayoutID, dry bool, baseVersion *int,
	edit func(r store.Reads, cur Layout, apps []App) (layoutEdit, error)) (WriteResult[Layout], error) {
	var zero WriteResult[Layout]
	if err := a.validate(); err != nil {
		return zero, err
	}
	info, err := layoutInfoOf(id)
	if err != nil {
		return zero, err
	}
	var res WriteResult[Layout]
	err = s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		apps, err := tx.ListApps(ctx)
		if err != nil {
			return storeErr(err, "failed to list apps")
		}
		cur, err := s.effective(ctx, tx.Reads, id, apps)
		if err != nil {
			return err
		}
		if baseVersion != nil && *baseVersion != cur.Version {
			return herr.New("layout_conflict",
				fmt.Sprintf("layout %s is at version %d, the request is based on version %d", id, cur.Version, *baseVersion),
				"GET the layout again and resubmit on the latest version")
		}
		e, err := edit(tx.Reads, cur, apps)
		if err != nil {
			return err
		}
		loc := resolveLocale(ctx, tx.Reads)
		if info.Phone {
			fixed := uikit.CopyForDevice(e.items, true)
			if !uikit.EqualItems(fixed, e.items) {
				e.items = fixed
				e.warnings = append(e.warnings, i18n.T(loc, "layout.warn.noXlOnPhone"))
			}
		}
		e.hidden = dedupeHidden(e.hidden, e.items)
		before := layoutSnapshot(cur.Items, cur.Hidden)
		after := layoutSnapshot(e.items, e.hidden)
		if e.summary == "" {
			e.summary = layoutDiffSummary(cur, e.items, e.hidden, appNames(apps), loc)
		}
		next := cur.Version + 1
		changeID, noChange, plan, err := s.commit(ctx, tx, a, dry, change{
			kind: "layout", target: "layout:" + string(id), summary: e.summary, before: before, after: after,
		}, func() error {
			itemsJSON, _ := json.Marshal(nonNilItems(e.items))
			hiddenJSON, _ := json.Marshal(nonNilStrings(e.hidden))
			return tx.PutLayout(ctx, store.LayoutRow{
				ID: string(id), Version: next, Items: string(itemsJSON), Hidden: string(hiddenJSON),
				UpdatedBy: string(a), UpdatedAt: s.d.Now().UnixMilli(),
			})
		})
		if err != nil {
			return err
		}
		version := cur.Version
		if noChange {
			note := e.noChangeNote
			if note == "" {
				note = i18n.T(loc, "ui.noChange")
			}
			e.warnings = append(e.warnings, note)
		} else {
			version = next
		}
		res = withPlan(newResult(dry, changeID, e.warnings, buildLayout(id, info, version, e.items, e.hidden)), plan)
		return nil
	})
	if err != nil {
		return zero, wrapTx(err)
	}
	return res, nil
}

// wrapTx leaves herr errors alone and wraps anything else as a store error.
func wrapTx(err error) error { return storeErr(err, "database error") }

func nonNilItems(i []uikit.Item) []uikit.Item {
	if i == nil {
		return []uikit.Item{}
	}
	return i
}

func nonNilStrings(i []string) []string {
	if i == nil {
		return []string{}
	}
	return i
}

// dedupeHidden removes duplicates and apps that are in items.
func dedupeHidden(hidden []string, items []uikit.Item) []string {
	in := map[string]bool{}
	for _, it := range items {
		if it.Kind == uikit.KindApp {
			in[it.AppID] = true
		}
	}
	out := []string{}
	for _, id := range hidden {
		if !in[id] {
			in[id] = true
			out = append(out, id)
		}
	}
	return out
}

// SaveLayout stores a whole layout (front-end editing). The base version must
// equal the current one, otherwise layout_conflict.
func (s *UIService) SaveLayout(ctx context.Context, a Actor, id LayoutID, req SaveLayoutReq) (WriteResult[Layout], error) {
	base := req.BaseVersion
	return s.editLayout(ctx, a, id, false, &base, func(_ store.Reads, cur Layout, apps []App) (layoutEdit, error) {
		exists := make(map[string]bool, len(apps))
		for _, ap := range apps {
			exists[ap.ID] = true
		}
		if err := validateItems(req.Items, exists); err != nil {
			return layoutEdit{}, err
		}
		return layoutEdit{items: slices.Clone(req.Items), hidden: slices.Clone(req.Hidden)}, nil
	})
}

func validateItems(items []uikit.Item, exists map[string]bool) error {
	seen := map[string]bool{}
	for i, it := range items {
		if !it.Size.Valid() {
			return herr.New("invalid_size", fmt.Sprintf("item %d (%s) has size %q", i, it.Key, it.Size), "use one of icon, s, m, l, xl")
		}
		if (it.X == nil) != (it.Y == nil) {
			return herr.New("invalid_layout", fmt.Sprintf("item %d (%s) must set both x and y or neither", i, it.Key), "omit x and y or provide both")
		}
		if it.X != nil && (*it.X < 0 || *it.Y < 0 || *it.X > 200 || *it.Y > 200) {
			return herr.New("invalid_layout", fmt.Sprintf("item %d (%s) coordinates (%d,%d) out of range", i, it.Key, *it.X, *it.Y), "x and y must be between 0 and 200")
		}
		if seen[it.Key] {
			return herr.New("invalid_layout", "duplicate item key "+it.Key, "every item key must be unique")
		}
		seen[it.Key] = true
		switch it.Kind {
		case uikit.KindApp:
			if !appKeyRe(it.AppID).MatchString(it.Key) {
				return herr.New("invalid_layout", fmt.Sprintf("item key %q does not match app_id %q", it.Key, it.AppID),
					`an app item key is "app:<app_id>" or "app:<app_id>#<8 of a-z0-9>"`)
			}
			if !exists[it.AppID] {
				return appNotFound(it.AppID)
			}
		case uikit.KindSpacer:
			if !spacerKeyRe.MatchString(it.Key) || it.AppID != "" {
				return herr.New("invalid_layout", fmt.Sprintf("spacer item %q is malformed", it.Key), `a spacer key is "spacer:<up to 16 of A-Za-z0-9_->" and it has no app_id`)
			}
			if it.Size != uikit.SizeIcon && it.Size != uikit.SizeS {
				return herr.New("invalid_size", "a spacer can only be icon or s", "use size icon or s for spacers")
			}
		default:
			return herr.New("invalid_layout", fmt.Sprintf("item %d has kind %q", i, it.Kind), "kind must be app or spacer")
		}
	}
	return nil
}

// LayoutOp applies one step edit to a layout.
func (s *UIService) LayoutOp(ctx context.Context, a Actor, id LayoutID, op LayoutOp, dryRun bool) (WriteResult[Layout], error) {
	return s.editLayout(ctx, a, id, dryRun, nil, func(r store.Reads, cur Layout, apps []App) (layoutEdit, error) {
		return s.applyOp(ctx, r, id, cur, apps, op)
	})
}

// appKeyReCache memoizes the per-app item key pattern.
var appKeyReCache sync.Map // app id → *regexp.Regexp

// appKeyRe matches the item keys of one app: "app:<app_id>" optionally with an
// 8-character instance suffix.
func appKeyRe(appID string) *regexp.Regexp {
	if re, ok := appKeyReCache.Load(appID); ok {
		return re.(*regexp.Regexp)
	}
	re := regexp.MustCompile(`^app:` + regexp.QuoteMeta(appID) + `(#[a-z0-9]{8})?$`)
	appKeyReCache.Store(appID, re)
	return re
}

// newInstanceKey returns the key of one more block of an app:
// "app:<id>" while no block uses it, otherwise "app:<id>" plus a fresh 8-char
// suffix that does not collide with an existing key.
func newInstanceKey(appID string, items []uikit.Item) string {
	base := uikit.AppKey(appID)
	taken := make(map[string]bool, len(items))
	for _, it := range items {
		taken[it.Key] = true
	}
	if !taken[base] {
		return base
	}
	for {
		k := base + "#" + randSuffix(8)
		if !taken[k] {
			return k
		}
	}
}

// resolveRef turns an op reference into an item key: a key passes
// through; a bare app id means the app's first instance in list order, or
// "app:<id>" when it has none.
func resolveRef(items []uikit.Item, ref string) string {
	if strings.HasPrefix(ref, "app:") || strings.HasPrefix(ref, "spacer:") {
		return ref
	}
	for _, it := range items {
		if it.Kind == uikit.KindApp && it.AppID == ref {
			return it.Key
		}
	}
	return uikit.AppKey(ref)
}

func itemNotFound(key string) error {
	return herr.New("layout_item_not_found", "no item "+key+" in this layout", "call layout_get to see item keys; hidden apps must be restored first")
}

// sizeWarningText is the enlarged-icon fallback hint one size carries.
func sizeWarningText(s uikit.Size, loc ...i18n.Locale) string {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	return i18n.T(l, "layout.warn.iconFallback", string(s))
}

// sizeWarning reports the enlarged-icon fallback hint: it fires
// only when the app declared no widget covering s, so an app that serves the
// size stays silent.
func sizeWarning(apps []App, it uikit.Item, s uikit.Size, loc ...i18n.Locale) []string {
	if it.Kind != uikit.KindApp || s == uikit.SizeIcon {
		return nil
	}
	for i := range apps {
		if apps[i].ID != it.AppID {
			continue
		}
		for _, w := range parseWidgets(apps[i].Widgets) {
			if slices.Contains(w.Sizes, s) {
				return nil
			}
		}
	}
	return []string{sizeWarningText(s, loc...)}
}

func findItem(items []uikit.Item, key string) int {
	return slices.IndexFunc(items, func(it uikit.Item) bool { return it.Key == key })
}

func opGrid(id LayoutID, info layoutInfo, cur Layout, opBandRows int) uikit.Grid {
	g := info.Grid
	if id == LayoutDesktopHorizontal {
		if opBandRows >= 4 && opBandRows <= 8 {
			g.BandRows = opBandRows
		} else if cur.Grid.BandRows >= 4 && cur.Grid.BandRows <= 8 {
			g.BandRows = cur.Grid.BandRows
		}
	}
	return g
}

func (s *UIService) applyOp(ctx context.Context, r store.Reads, id LayoutID, cur Layout, apps []App, op LayoutOp) (layoutEdit, error) {
	info, _ := layoutInfoOf(id)
	names := appNames(apps)
	exists := func(appID string) bool { _, ok := names[appID]; return ok }
	items := slices.Clone(cur.Items)
	hidden := slices.Clone(cur.Hidden)

	switch op.Op {
	case "place":
		if op.AppID == "" {
			return layoutEdit{}, herr.New("invalid_layout_op", "place needs app_id", "pass app_id")
		}
		if !exists(op.AppID) {
			return layoutEdit{}, appNotFound(op.AppID)
		}
		if op.Size != "" && !op.Size.Valid() {
			return layoutEdit{}, herr.New("invalid_size", fmt.Sprintf("size %q is invalid", op.Size), "use one of icon, s, m, l, xl")
		}
		// place works on the first instance unless new_instance is set.
		var key string
		if op.NewInstance {
			key = newInstanceKey(op.AppID, items)
		} else {
			key = resolveRef(items, op.AppID)
		}
		pos := findItem(items, key)
		item := uikit.Item{Key: key, Kind: uikit.KindApp, AppID: op.AppID, Size: uikit.SizeIcon}
		prevSize := uikit.SizeIcon
		if pos >= 0 {
			item = items[pos]
			prevSize = item.Size
		}
		wasHidden := slices.Contains(hidden, op.AppID)
		if op.Size != "" {
			item.Size = op.Size
		}
		if op.Index == nil && op.Before == "" && op.After == "" && op.At != nil {
			if op.At[0] < 0 || op.At[1] < 0 {
				return layoutEdit{}, herr.New("invalid_position", "at must be non-negative grid coordinates [x, y]", "pass at as [x, y] with x, y ≥ 0")
			}
			g := info.Grid
			if id == LayoutDesktopHorizontal {
				if op.BandRows >= 4 && op.BandRows <= 8 {
					g.BandRows = op.BandRows
				} else if cur.Grid.BandRows >= 4 && cur.Grid.BandRows <= 8 {
					g.BandRows = cur.Grid.BandRows
				} else if _, h := uikit.Dims(item.Size, info.Phone); op.At[1]+h > g.BandRows && op.At[1]+h <= 8 {
					g.BandRows = 8
				}
			}
			merged := slices.Clone(items)
			if pos >= 0 {
				merged[pos] = item
			} else {
				merged = append(merged, item)
				pos = len(merged) - 1
			}
			out := uikit.PlaceFree(merged, g, pos, op.At[0], op.At[1], info.Phone)
			hidden = slices.DeleteFunc(hidden, func(h string) bool { return h == op.AppID })
			loc := resolveLocale(ctx, r)
			summary := i18n.T(loc, "layout.op.move", nameOf(names, op.AppID))
			if op.NewInstance {
				summary = i18n.T(loc, "layout.op.addNew", nameOf(names, op.AppID))
			} else if wasHidden {
				summary = i18n.T(loc, "layout.op.putBack", nameOf(names, op.AppID))
			}
			var warns []string
			if op.Size != "" {
				warns = sizeWarning(apps, item, item.Size, loc)
			}
			return layoutEdit{items: out, hidden: hidden, summary: summary, warnings: warns}, nil
		}
		rest := uikit.Remove(items, key)
		idx := len(rest)
		switch {
		case op.Index != nil:
			if *op.Index < 0 {
				return layoutEdit{}, herr.New("invalid_position", "index must be ≥ 0", "use index 0 for the first position")
			}
			idx = min(*op.Index, len(rest))
		case op.Before != "" || op.After != "":
			ref, after := op.Before, false
			if ref == "" {
				ref, after = op.After, true
			}
			rk := resolveRef(items, ref)
			if rk == key {
				return layoutEdit{}, herr.New("invalid_position", "an item cannot be placed relative to itself", "pick another reference item")
			}
			ri := findItem(rest, rk)
			if ri < 0 {
				return layoutEdit{}, itemNotFound(rk)
			}
			idx = ri
			if after {
				idx = ri + 1
			}
		}
		out := uikit.Move(append(slices.Clone(rest), item), key, idx)
		hidden = slices.DeleteFunc(hidden, func(h string) bool { return h == op.AppID })
		loc := resolveLocale(ctx, r)
		var summary string
		switch {
		case op.NewInstance:
			summary = i18n.T(loc, "layout.op.addAnother", nameOf(names, op.AppID))
		case pos >= 0 && item.Size != prevSize:
			summary = i18n.T(loc, "layout.op.resize", nameOf(names, op.AppID), string(item.Size))
		case pos >= 0:
			summary = i18n.T(loc, "layout.op.move", nameOf(names, op.AppID))
		case wasHidden:
			summary = i18n.T(loc, "layout.op.restore", nameOf(names, op.AppID))
		default:
			summary = i18n.T(loc, "layout.op.place", nameOf(names, op.AppID))
		}
		var warns []string
		if op.Size != "" {
			warns = sizeWarning(apps, item, item.Size, loc)
		}
		return layoutEdit{items: out, hidden: hidden, summary: summary, warnings: warns}, nil

	case "resize":
		key := op.Key
		if key == "" {
			key = op.AppID
		}
		if key == "" {
			return layoutEdit{}, herr.New("invalid_layout_op", "resize needs key (or app_id)", "pass key, e.g. app:<id>")
		}
		key = resolveRef(items, key) // a bare app_id resizes its first instance
		if !op.Size.Valid() {
			return layoutEdit{}, herr.New("invalid_size", fmt.Sprintf("size %q is invalid", op.Size), "use one of icon, s, m, l, xl")
		}
		pos := findItem(items, key)
		if pos < 0 {
			return layoutEdit{}, itemNotFound(key)
		}
		it := items[pos]
		if it.Kind == uikit.KindSpacer && op.Size != uikit.SizeIcon && op.Size != uikit.SizeS {
			return layoutEdit{}, herr.New("invalid_size", "a spacer can only be icon or s", "use size icon or s for spacers")
		}
		loc := resolveLocale(ctx, r)
		summary := i18n.T(loc, "layout.op.resizeSpacer")
		if it.Kind == uikit.KindApp {
			summary = i18n.T(loc, "layout.op.resize", nameOf(names, it.AppID), string(op.Size))
		}
		g := opGrid(id, info, cur, op.BandRows)
		return layoutEdit{items: uikit.ResizeSafe(items, key, op.Size, g, info.Phone), hidden: hidden, summary: summary, warnings: sizeWarning(apps, it, op.Size, loc)}, nil

	case "remove":
		key := op.Key
		if key == "" {
			key = op.AppID
		}
		if key == "" {
			return layoutEdit{}, herr.New("invalid_layout_op", "remove needs app_id or key", "pass app_id, or key such as spacer:<id>")
		}
		key = resolveRef(items, key) // a bare app_id removes its first instance
		pos := findItem(items, key)
		loc := resolveLocale(ctx, r)
		if pos < 0 {
			if appID := strings.TrimPrefix(key, "app:"); strings.HasPrefix(key, "app:") && slices.Contains(hidden, appID) {
				return layoutEdit{items: items, hidden: hidden, summary: i18n.T(loc, "layout.op.remove", nameOf(names, appID))}, nil // already hidden: no change
			}
			return layoutEdit{}, itemNotFound(key)
		}
		it := items[pos]
		g := opGrid(id, info, cur, op.BandRows)
		if it.Kind == uikit.KindSpacer {
			return layoutEdit{items: uikit.RemoveCompact(items, key, g, info.Phone), hidden: hidden, summary: i18n.T(loc, "layout.op.removeSpacer")}, nil
		}
		out := uikit.RemoveCompact(items, key, g, info.Phone)
		// The app only goes into hidden when its last block in this
		// layout is gone.
		if !slices.ContainsFunc(out, func(x uikit.Item) bool { return x.Kind == uikit.KindApp && x.AppID == it.AppID }) {
			hidden = append(hidden, it.AppID)
		}
		return layoutEdit{items: out, hidden: hidden, summary: i18n.T(loc, "layout.op.remove", nameOf(names, it.AppID))}, nil

	case "restore":
		if op.AppID == "" {
			return layoutEdit{}, herr.New("invalid_layout_op", "restore needs app_id", "pass app_id")
		}
		if !exists(op.AppID) {
			return layoutEdit{}, appNotFound(op.AppID)
		}
		index := -1
		if op.Index != nil {
			if *op.Index < 0 {
				return layoutEdit{}, herr.New("invalid_position", "index must be ≥ 0", "use index 0 for the first position")
			}
			index = *op.Index
		}
		hidden = slices.DeleteFunc(hidden, func(h string) bool { return h == op.AppID })
		loc := resolveLocale(ctx, r)
		return layoutEdit{items: uikit.Restore(items, op.AppID, index), hidden: hidden, summary: i18n.T(loc, "layout.op.restore", nameOf(names, op.AppID))}, nil

	case "add_spacer":
		if op.Size != uikit.SizeIcon && op.Size != uikit.SizeS {
			return layoutEdit{}, herr.New("invalid_size", fmt.Sprintf("spacer size %q is invalid", op.Size), "use size icon or s")
		}
		index := -1
		if op.Index != nil {
			if *op.Index < 0 {
				return layoutEdit{}, herr.New("invalid_position", "index must be ≥ 0", "use index 0 for the first position")
			}
			index = *op.Index
		}
		loc := resolveLocale(ctx, r)
		return layoutEdit{items: uikit.AddSpacer(items, uikit.NewSpacerKey(), op.Size, index), hidden: hidden, summary: i18n.T(loc, "layout.op.addSpacer")}, nil

	case "arrange":
		out, err := uikit.Arrange(items, op.Mode, names)
		if err != nil {
			return layoutEdit{}, err
		}
		loc := resolveLocale(ctx, r)
		summary := i18n.T(loc, "layout.op.arrangeWidgets")
		if op.Mode == uikit.ArrangeByName {
			summary = i18n.T(loc, "layout.op.arrangeByName")
		}
		return layoutEdit{items: out, hidden: hidden, summary: summary}, nil

	case "copy_from":
		_, err := layoutInfoOf(op.From)
		if err != nil {
			return layoutEdit{}, err
		}
		if op.From == id {
			return layoutEdit{}, herr.New("invalid_layout_op", "cannot copy a layout onto itself", "pick a different source layout")
		}
		src, err := s.effective(ctx, r, op.From, apps)
		if err != nil {
			return layoutEdit{}, err
		}
		loc := resolveLocale(ctx, r)
		copied := uikit.CopyForDevice(src.Items, info.Phone)
		var warns []string
		if !uikit.EqualItems(copied, src.Items) {
			warns = append(warns, i18n.T(loc, "layout.warn.noXlOnPhone"))
		}
		return layoutEdit{items: copied, hidden: slices.Clone(src.Hidden), summary: i18n.T(loc, "layout.op.copyFrom", i18n.T(loc, "layout.label."+string(op.From))), warnings: warns,
			noChangeNote: i18n.T(loc, "layout.warn.copyNoChange")}, nil
	}
	return layoutEdit{}, herr.New("invalid_layout_op", fmt.Sprintf("unknown op %q", op.Op),
		"use place, resize, remove, restore, add_spacer, arrange or copy_from")
}

// copyNoChangeWarning is what a copy_from reports when the target layout
// already equals its source. That is the normal state of a layout that was
// never written: until the first write it mirrors its source, so the copy
// finds nothing to do.
const copyNoChangeWarning = "目标布局已与来源一致（镜像布局首次写入前自动跟随来源），未复制、未记录变更"
