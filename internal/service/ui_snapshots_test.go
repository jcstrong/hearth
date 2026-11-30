package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// newSnapshotTest is newUITest with a clock the test moves: every change is
// stamped with it, and the debounce goes by those stamps.
func newSnapshotTest(t *testing.T) (*UIService, *store.Store, *time.Time) {
	t.Helper()
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Unix(2_000_000, 0)
	return New(Deps{Store: st, Now: func() time.Time { return now }}).UI, st, &now
}

// waitQuiet moves the clock past the quiet period.
func waitQuiet(now *time.Time) { *now = now.Add(SnapshotQuiet) }

func mustEncode(t *testing.T, st SnapshotState) []byte {
	t.Helper()
	b, err := st.encode()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustSnapshots(t *testing.T, svc *UIService) []Snapshot {
	t.Helper()
	list, err := svc.Snapshots(bg)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// mustCapture does what the debounce loop does once the home screen is left
// alone: the clock moves past the quiet period and the loop looks.
func mustCapture(t *testing.T, svc *UIService, sn *Snapshotter, now *time.Time) {
	t.Helper()
	waitQuiet(now)
	if err := sn.check(bg); err != nil {
		t.Fatal(err)
	}
}

// storedState decodes the state a snapshot row holds.
func storedState(t *testing.T, svc *UIService, id string) SnapshotState {
	t.Helper()
	row, err := svc.d.Store.Reads().GetSnapshot(bg, id)
	if err != nil {
		t.Fatal(err)
	}
	var st SnapshotState
	if err := json.Unmarshal([]byte(row.State), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func stateNow(t *testing.T, svc *UIService) SnapshotState {
	t.Helper()
	st, err := svc.decorationState(bg, svc.d.Store.Reads())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func currentHash(t *testing.T, svc *UIService) string {
	t.Helper()
	h, err := svc.currentStateHash(bg, svc.d.Store.Reads())
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func mustSetMeta(t *testing.T, svc *UIService, id string, p AppMetaPatch) {
	t.Helper()
	if _, err := svc.SetMeta(bg, ActorUser, id, p, false); err != nil {
		t.Fatal(err)
	}
}

func mustSetAppearance(t *testing.T, svc *UIService, id string, p AppearancePatch) {
	t.Helper()
	if _, err := svc.SetAppearance(bg, ActorUser, id, p, false); err != nil {
		t.Fatal(err)
	}
}

// targets lists "kind:target" of the changes a restore made, in their order.
func changeTargets(changes []Change) []string {
	out := make([]string, len(changes))
	for i, c := range changes {
		out[i] = c.Kind + ":" + c.Target
	}
	return out
}

func gotChanges(t *testing.T, svc *UIService) []Change {
	t.Helper()
	list, err := svc.Changes(bg, ChangeQuery{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestSnapshotStateCoversOnlyTheDecoration(t *testing.T) {
	svc, st, _ := newSnapshotTest(t)
	seedABC(t, st)
	if err := st.InsertApp(bg, store.App{ID: "l", HostID: "local", Name: "Link", Kind: "link", URL: "http://x.test/",
		Owner: "t", Source: "manual", Status: "active", CreatedAt: 4, UpdatedAt: 4}); err != nil {
		t.Fatal(err)
	}
	start := currentHash(t, svc)

	// Not part of a snapshot: where an app points, and what it declares.
	ws := []WidgetDecl{{Name: "status", Sizes: []uikit.Size{uikit.SizeS}}}
	mustSetMeta(t, svc, "a", AppMetaPatch{Widgets: &ws})
	ins := []Integration{{Name: "weather"}}
	mustSetMeta(t, svc, "a", AppMetaPatch{Integrations: &ins})
	mustSetMeta(t, svc, "l", AppMetaPatch{URL: strp("http://y.test/")})
	if got := currentHash(t, svc); got != start {
		t.Fatalf("widgets, integrations or the url changed the state: %s != %s", got, start)
	}

	// Part of it, one kind of change at a time.
	steps := []struct {
		name string
		do   func()
	}{
		{"description", func() { mustSetMeta(t, svc, "a", AppMetaPatch{Description: strp("d")}) }},
		{"name", func() { mustSetMeta(t, svc, "a", AppMetaPatch{Name: strp("Alpha 2")}) }},
		{"icon", func() { mustSetAppearance(t, svc, "a", AppearancePatch{Icon: &IconPatch{Glyph: strp("Z")}}) }},
		{"layout", func() { mustOp(t, svc, LayoutDesktopHorizontal, LayoutOp{Op: "remove", AppID: "b"}) }},
		{"theme", func() { mustTheme(t, svc, ThemePatch{Radius: intp(16)}) }},
		{"palette", func() {
			if _, err := svc.UpsertPalette(bg, ActorUser, goodPalette("mine"), false); err != nil {
				t.Fatal(err)
			}
		}},
		{"settings", func() {
			if _, err := svc.SetSettings(bg, ActorUser, SettingsPatch{DisplayName: strp("家里")}, false); err != nil {
				t.Fatal(err)
			}
		}},
	}
	prev := start
	for _, step := range steps {
		step.do()
		got := currentHash(t, svc)
		if got == prev {
			t.Fatalf("a change of the %s did not change the state", step.name)
		}
		prev = got
	}

	// The JSON is its own normal form: decoding and encoding it again gives
	// the same bytes, so the hash of a state read back can be compared.
	raw := mustEncode(t, stateNow(t, svc))
	var again SnapshotState
	if err := json.Unmarshal(raw, &again); err != nil {
		t.Fatal(err)
	}
	if string(mustEncode(t, again)) != string(raw) {
		t.Fatalf("state is not a normal form:\n%s\n%s", raw, mustEncode(t, again))
	}
	for _, want := range []string{`"layouts":[`, `"theme":{`, `"palettes":[`, `"settings":{`, `"apps":[`, `"stored":`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("state lacks %s: %s", want, raw)
		}
	}
	for _, unwanted := range []string{"widgets", "integrations", `"url"`} {
		if strings.Contains(string(raw), unwanted) {
			t.Fatalf("state carries %s: %s", unwanted, raw)
		}
	}
	// A layout that was never saved is recorded as following its source.
	stored := map[LayoutID]bool{}
	for _, l := range stateNow(t, svc).Layouts {
		stored[l.ID] = l.Stored
	}
	if !stored[LayoutDesktopHorizontal] || stored[LayoutDesktopVertical] || stored[LayoutPhoneVertical] || stored[LayoutPhoneHorizontal] {
		t.Fatalf("stored flags = %v", stored)
	}
}

func TestSnapshotterDebounces(t *testing.T) {
	svc, st, now := newSnapshotTest(t)
	seedABC(t, st)
	sn := NewSnapshotter(svc, SnapshotEvery, SnapshotQuiet)

	// Nothing has changed: there is nothing to keep.
	if err := sn.check(bg); err != nil {
		t.Fatal(err)
	}
	if got := mustSnapshots(t, svc); len(got) != 0 {
		t.Fatalf("snapshots without a change: %+v", got)
	}

	// A change is not kept at once.
	mustTheme(t, svc, ThemePatch{Scheme: strp("celadon")})
	if err := sn.check(bg); err != nil {
		t.Fatal(err)
	}
	if got := mustSnapshots(t, svc); len(got) != 0 || sn.primed {
		t.Fatalf("kept before the quiet period: %+v primed %v", got, sn.primed)
	}

	// Left alone long enough: one snapshot, taken automatically.
	mustCapture(t, svc, sn, now)
	list := mustSnapshots(t, svc)
	if len(list) != 1 || list[0].Origin != SnapshotOriginAuto || !list[0].Current || list[0].Hash != currentHash(t, svc) {
		t.Fatalf("after the quiet period: %+v", list)
	}
	if s := list[0].Summary; s != "青瓷 · 3 块 · 3 个应用" {
		t.Fatalf("summary = %q", s)
	}
	first := list[0].ID

	// The same state looked at again adds nothing.
	if err := sn.check(bg); err != nil {
		t.Fatal(err)
	}
	if got := mustSnapshots(t, svc); len(got) != 1 {
		t.Fatalf("a second snapshot of the same state: %+v", got)
	}

	// Another state is another snapshot.
	mustTheme(t, svc, ThemePatch{Scheme: strp("ink")})
	mustCapture(t, svc, sn, now)
	if got := mustSnapshots(t, svc); len(got) != 2 {
		t.Fatalf("two states should be two snapshots: %+v", got)
	}

	// Coming back to a state that is a snapshot already does not duplicate
	// it: that snapshot is current again, from now on.
	before := mustSnapshots(t, svc)
	mustTheme(t, svc, ThemePatch{Scheme: strp("celadon")})
	mustCapture(t, svc, sn, now)
	after := mustSnapshots(t, svc)
	if len(after) != 2 || after[0].ID != first || !after[0].Current || after[0].CreatedAt != before[1].CreatedAt ||
		after[0].UpdatedAt <= before[1].UpdatedAt || after[1].Current {
		t.Fatalf("a state that returned:\nbefore %+v\nafter  %+v", before, after)
	}

	// A change that arrived since the loop last looked is not swept into a
	// snapshot: the quiet period starts over with it.
	seq, _, err := svc.d.Store.Reads().DecorationChangeStamp(bg)
	if err != nil {
		t.Fatal(err)
	}
	mustTheme(t, svc, ThemePatch{Scheme: strp("dusk")})
	if decided, err := svc.captureIfQuiet(bg, seq, SnapshotQuiet); err != nil || decided {
		t.Fatalf("a stale sequence was decided: %v %v", decided, err)
	}
	if err := sn.check(bg); err != nil {
		t.Fatal(err)
	}
	if got := mustSnapshots(t, svc); len(got) != 2 || got[0].Current {
		t.Fatalf("kept while the change is too recent: %+v", got)
	}
	mustCapture(t, svc, sn, now)
	if got := mustSnapshots(t, svc); len(got) != 3 || !got[0].Current {
		t.Fatalf("third state: %+v", got)
	}
}

func TestSnapshotterResumesAfterARestart(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(bg, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	seedABC(t, st)
	now := time.Unix(2_000_000, 0)
	svc := New(Deps{Store: st, Now: func() time.Time { return now }}).UI

	// Changes already quiet when the server comes up are kept at the first
	// look, as if the last process had never stopped.
	mustTheme(t, svc, ThemePatch{Radius: intp(16)})
	now = now.Add(SnapshotQuiet)
	sn := NewSnapshotter(svc, SnapshotEvery, SnapshotQuiet)
	if err := sn.check(bg); err != nil {
		t.Fatal(err)
	}
	if got := mustSnapshots(t, svc); len(got) != 1 || !got[0].Current {
		t.Fatalf("a restart did not catch up: %+v", got)
	}

	// A write from another process (the CLI, `hearth mcp`) counts as well.
	other := openSecond(t, st, dir)
	if _, err := other.SetTheme(bg, ActorCLI, ThemePatch{Scheme: strp("dusk")}, false); err != nil {
		t.Fatal(err)
	}
	now = now.Add(SnapshotQuiet)
	if err := sn.check(bg); err != nil {
		t.Fatal(err)
	}
	if list := mustSnapshots(t, svc); len(list) != 2 || list[0].Hash != currentHash(t, svc) {
		t.Fatalf("a change from another connection: %+v", list)
	}
	if th, _ := svc.Theme(bg); th.Params.Scheme != "dusk" || th.Params.Radius != 16 {
		t.Fatalf("theme = %+v", th.Params)
	}
}

func TestSnapshotsKeepTheNewestTen(t *testing.T) {
	svc, st, now := newSnapshotTest(t)
	seedABC(t, st)
	sn := NewSnapshotter(svc, SnapshotEvery, SnapshotQuiet)
	for radius := 8; radius < 19; radius++ {
		mustTheme(t, svc, ThemePatch{Radius: intp(radius)})
		mustCapture(t, svc, sn, now)
	}
	list := mustSnapshots(t, svc)
	if len(list) != 10 {
		t.Fatalf("kept %d snapshots, want 10", len(list))
	}
	if !list[0].Current || list[9].UpdatedAt >= list[0].UpdatedAt {
		t.Fatalf("order = %+v", list)
	}
	for _, s := range list {
		if st := storedState(t, svc, s.ID); st.Theme.Radius == 8 {
			t.Fatal("the snapshot updated longest ago is still there")
		}
	}
}

func TestSnapshotListAndDetail(t *testing.T) {
	svc, st, now := newSnapshotTest(t)
	seedABC(t, st)
	if _, err := svc.UpsertPalette(bg, ActorUser, goodPalette("mine"), false); err != nil {
		t.Fatal(err)
	}
	mustTheme(t, svc, ThemePatch{Scheme: strp("mine"), Mode: strp("dark")})
	sn := NewSnapshotter(svc, SnapshotEvery, SnapshotQuiet)
	mustCapture(t, svc, sn, now)
	snap := mustSnapshots(t, svc)[0]

	d, err := svc.Snapshot(bg, snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != snap.ID || !d.Current || d.State.Theme.Scheme != "mine" || len(d.State.Apps) != 3 || len(d.State.Layouts) != 4 {
		t.Fatalf("detail = %+v", d)
	}
	if d.Tokens.Light["canvas"] == "" || d.Tokens.Dark["canvas"] == "" || d.Tokens.Night["canvas"] != "#000000" {
		t.Fatalf("tokens = %+v", d.Tokens)
	}
	// The tokens come from the snapshot's own palettes …
	set := paletteSet{"mine": goodPalette("mine")}
	want, _ := uikit.Tokens(d.State.Theme, set, uikit.ModeDark)
	if d.Tokens.Dark["accent"] != want["accent"] {
		t.Fatalf("dark accent = %s, want %s", d.Tokens.Dark["accent"], want["accent"])
	}
	// … so the detail still draws once the palette is gone.
	mustTheme(t, svc, ThemePatch{Scheme: strp("ink")})
	if _, err := svc.RemovePalette(bg, ActorUser, "mine"); err != nil {
		t.Fatal(err)
	}
	d, err = svc.Snapshot(bg, snap.ID)
	if err != nil || d.Current || d.Tokens.Dark["accent"] != want["accent"] {
		t.Fatalf("detail after the palette went: %+v %v", d, err)
	}
	if got := mustSnapshots(t, svc); len(got) != 1 || got[0].Current {
		t.Fatalf("a changed home screen still shows the snapshot as current: %+v", got)
	}

	if _, err := svc.Snapshot(bg, "snp_nothere00"); errCode(err) != "snapshot_not_found" {
		t.Fatalf("unknown snapshot: %v", err)
	}
	// A row that does not decode, or whose theme has no palette, is reported
	// instead of failing obscurely.
	broken := `{"theme":{"scheme":"gone","neutral":"auto","card":"tonal","radius":12,"gap":12,"icons":"color","mode":"system","flow":"horizontal"},"palettes":[],"settings":{"display_name":"","favicon":""},"apps":[]}`
	for _, state := range []string{`{"theme":`, broken} {
		var id string
		err := st.WithTx(bg, func(tx *store.Tx) error {
			row, _, err := tx.PutSnapshot(bg, store.SnapshotRow{ID: newSnapshotID(), Hash: "bad " + state[len(state)-8:],
				State: state, Summary: "s", Origin: SnapshotOriginAuto, CreatedAt: 1, UpdatedAt: 1})
			id = row.ID
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Snapshot(bg, id); errCode(err) != "store_error" {
			t.Fatalf("state %q: %v", state, err)
		}
	}
}

func TestRestoreSnapshotBringsTheLookBack(t *testing.T) {
	svc, st, now := newSnapshotTest(t)
	seedABC(t, st)
	h := LayoutDesktopHorizontal
	if _, err := svc.UpsertPalette(bg, ActorUser, goodPalette("mine"), false); err != nil {
		t.Fatal(err)
	}
	mustTheme(t, svc, ThemePatch{Scheme: strp("mine"), Radius: intp(16)})
	mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "b", Size: uikit.SizeM})
	mustOp(t, svc, h, LayoutOp{Op: "add_spacer", Size: uikit.SizeS})
	mustSetAppearance(t, svc, "a", AppearancePatch{Name: strp("Alpha 2"), Icon: &IconPatch{Glyph: strp("Z")}})
	mustSetMeta(t, svc, "b", AppMetaPatch{Description: strp("desc")})
	if _, err := svc.SetSettings(bg, ActorUser, SettingsPatch{DisplayName: strp("家里")}, false); err != nil {
		t.Fatal(err)
	}
	sn := NewSnapshotter(svc, SnapshotEvery, SnapshotQuiet)
	mustCapture(t, svc, sn, now)
	snap := mustSnapshots(t, svc)[0]

	// Everything the snapshot keeps is changed afterwards. The theme moves to
	// a palette the snapshot does not have, so the restore has to delete it
	// while the theme still uses it.
	if _, err := svc.UpsertPalette(bg, ActorUser, goodPalette("late"), false); err != nil {
		t.Fatal(err)
	}
	mustTheme(t, svc, ThemePatch{Scheme: strp("late"), Radius: intp(12)})
	mustOp(t, svc, h, LayoutOp{Op: "remove", AppID: "a"})
	for _, it := range mustLayout(t, svc, h).Items {
		if it.Kind == uikit.KindSpacer {
			mustOp(t, svc, h, LayoutOp{Op: "remove", Key: it.Key})
		}
	}
	mustSetAppearance(t, svc, "a", AppearancePatch{Name: strp("Alpha 3")})
	mustSetMeta(t, svc, "b", AppMetaPatch{Description: strp("other")})
	if _, err := svc.SetSettings(bg, ActorUser, SettingsPatch{DisplayName: strp("公司")}, false); err != nil {
		t.Fatal(err)
	}
	// A declaration made since is not part of a snapshot and must survive.
	ws := []WidgetDecl{{Name: "status", Sizes: []uikit.Size{uikit.SizeS}}}
	mustSetMeta(t, svc, "a", AppMetaPatch{Widgets: &ws})
	before := mustEncode(t, stateNow(t, svc))

	r, err := svc.RestoreSnapshot(bg, ActorUser, snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusApplied || r.ChangeID != "" {
		t.Fatalf("result = %+v", r)
	}
	got := r.Result

	// The home screen is the snapshot again.
	if got.Snapshot.ID != snap.ID || !got.Snapshot.Current || currentHash(t, svc) != snap.Hash {
		t.Fatalf("restored snapshot = %+v, hash %s", got.Snapshot, currentHash(t, svc))
	}
	if th, _ := svc.Theme(bg); th.Params.Scheme != "mine" || th.Params.Radius != 16 || th.Params.Mode != "system" {
		t.Fatalf("theme = %+v", th.Params)
	}
	if _, err := svc.d.Store.Reads().GetPalette(bg, "late"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the palette the snapshot does not have is still there: %v", err)
	}
	if l := mustLayout(t, svc, h); sizeOf(l.Items, "app:b") != uikit.SizeM || len(l.Hidden) != 0 || len(l.Items) != 4 {
		t.Fatalf("layout = %+v", l)
	}
	apps, _ := svc.HomeApps(bg)
	if apps[0].Name != "Alpha 2" || apps[0].Icon.Glyph.Char != "Z" || apps[1].Description != "desc" || len(apps[0].Widgets) != 1 {
		t.Fatalf("apps = %+v", apps)
	}
	if s, _ := svc.Settings(bg); s.DisplayName != "家里" {
		t.Fatalf("settings = %+v", s)
	}

	// What was replaced is kept, as a snapshot of its own kind.
	if got.PreRestore.Origin != SnapshotOriginPreRestore || got.PreRestore.Current || got.PreRestore.ID == snap.ID {
		t.Fatalf("pre-restore = %+v", got.PreRestore)
	}
	if kept := mustEncode(t, storedState(t, svc, got.PreRestore.ID)); string(kept) != string(before) {
		t.Fatalf("the pre-restore snapshot is not the state that was replaced:\n%s\n%s", kept, before)
	}
	// The restored snapshot is current from now on, so it leads the list,
	// right ahead of the one that was kept before the restore.
	if list := mustSnapshots(t, svc); len(list) != 2 || list[0].ID != snap.ID || list[1].ID != got.PreRestore.ID ||
		list[0].UpdatedAt < list[1].UpdatedAt {
		t.Fatalf("snapshots after restore = %+v", list)
	}

	// One change record per target that differed, in the order they were
	// written: the palette still in use goes only after the theme left it.
	want := []string{"theme:theme", "palette:palette:late", "layout:layout:" + string(h), "app:app:a", "app:app:b", "settings:settings"}
	if gotTargets := changeTargets(got.Changes); strings.Join(gotTargets, " ") != strings.Join(want, " ") {
		t.Fatalf("changes = %v, want %v", gotTargets, want)
	}
	for _, c := range got.Changes {
		if c.Actor != "user" || c.CreatedAt == 0 || !strings.HasPrefix(c.Summary, "还原快照：") {
			t.Fatalf("change = %+v", c)
		}
	}

	// Each one is an ordinary change: reverting it undoes that part alone.
	byTarget := map[string]Change{}
	for _, c := range got.Changes {
		byTarget[c.Target] = c
	}
	if _, err := svc.Revert(bg, ActorUser, byTarget["app:b"].ID, false); err != nil {
		t.Fatal(err)
	}
	if apps, _ := svc.HomeApps(bg); apps[1].Description != "other" {
		t.Fatalf("description after the revert = %q", apps[1].Description)
	}
	// The theme alone cannot go back: its palette was removed right after,
	// which is what the change log says of any such revert.
	if _, err := svc.Revert(bg, ActorUser, byTarget["theme"].ID, false); errCode(err) != "palette_not_found" {
		t.Fatalf("revert of the theme alone: %v", err)
	}

	// Undoing the whole restore: back to the snapshot that was kept first.
	back, err := svc.RestoreSnapshot(bg, ActorUser, got.PreRestore.ID)
	if err != nil || back.Result.Snapshot.ID != got.PreRestore.ID || !back.Result.Snapshot.Current {
		t.Fatalf("restore of the pre-restore snapshot: %+v %v", back, err)
	}
	if a, _ := svc.HomeApps(bg); a[0].Name != "Alpha 3" || len(a[0].Widgets) != 1 || a[1].Description != "other" {
		t.Fatalf("apps after going back = %+v", a)
	}
	if th, _ := svc.Theme(bg); th.Params.Scheme != "late" || th.Params.Radius != 12 {
		t.Fatalf("theme after going back = %+v", th.Params)
	}

	// A palette of the snapshot that was deleted since comes back before the
	// theme that needs it.
	mustTheme(t, svc, ThemePatch{Scheme: strp("ink")})
	if _, err := svc.RemovePalette(bg, ActorUser, "mine"); err != nil {
		t.Fatal(err)
	}
	again, err := svc.RestoreSnapshot(bg, ActorUser, snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if targets := changeTargets(again.Result.Changes); targets[0] != "palette:palette:mine" || targets[1] != "theme:theme" {
		t.Fatalf("changes = %v", targets)
	}
	if th, _ := svc.Theme(bg); th.Params.Scheme != "mine" || th.Params.Radius != 16 {
		t.Fatalf("theme = %+v", th.Params)
	}
	if p, err := svc.d.Store.Reads().GetPalette(bg, "mine"); err != nil || p.Name != "测试色" {
		t.Fatalf("palette mine = %+v %v", p, err)
	}
}

// A layout that only followed its source when the snapshot was taken goes
// back to following it, instead of the content it showed that day being
// frozen into a row of its own.
func TestRestoreSnapshotKeepsMirroringLayouts(t *testing.T) {
	svc, st, now := newSnapshotTest(t)
	seedABC(t, st)
	h, v := LayoutDesktopHorizontal, LayoutDesktopVertical
	mustOp(t, svc, h, LayoutOp{Op: "resize", AppID: "a", Size: uikit.SizeM})
	sn := NewSnapshotter(svc, SnapshotEvery, SnapshotQuiet)
	mustCapture(t, svc, sn, now)
	snap := mustSnapshots(t, svc)[0]

	// Later the vertical layout gets content of its own, and the source changes.
	mustOp(t, svc, v, LayoutOp{Op: "resize", AppID: "b", Size: uikit.SizeL})
	mustOp(t, svc, h, LayoutOp{Op: "resize", AppID: "c", Size: uikit.SizeL})
	if _, err := svc.d.Store.Reads().GetLayout(bg, string(v)); err != nil {
		t.Fatalf("the vertical layout should be stored by now: %v", err)
	}

	r, err := svc.RestoreSnapshot(bg, ActorUser, snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.d.Store.Reads().GetLayout(bg, string(v)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the vertical layout is still stored: %v", err)
	}
	hl, vl := mustLayout(t, svc, h), mustLayout(t, svc, v)
	if sizeOf(hl.Items, "app:a") != uikit.SizeM || sizeOf(hl.Items, "app:c") != uikit.SizeIcon {
		t.Fatalf("horizontal = %+v", hl.Items)
	}
	if sizeOf(vl.Items, "app:b") != uikit.SizeIcon || sizeOf(vl.Items, "app:a") != uikit.SizeM {
		t.Fatalf("vertical does not follow its source: %+v", vl.Items)
	}
	if !r.Result.Snapshot.Current || currentHash(t, svc) != snap.Hash {
		t.Fatal("restoring a snapshot must give exactly the snapshot's state back")
	}
	// The step is recorded like the others and reverts on its own (the change
	// log is newest first, so the first match is the restore's).
	var mirror *Change
	for _, c := range gotChanges(t, svc) {
		if c.Target == "layout:"+string(v) {
			m := c
			mirror = &m
			break
		}
	}
	if mirror == nil || !strings.Contains(mirror.Summary, "恢复跟随来源") {
		t.Fatalf("mirror change = %+v", mirror)
	}
	if _, err := svc.Revert(bg, ActorUser, mirror.ID, false); err != nil {
		t.Fatal(err)
	}
	if sizeOf(mustLayout(t, svc, v).Items, "app:b") != uikit.SizeL {
		t.Fatal("reverting the mirror change did not write the layout back")
	}
}

func TestRestoreSnapshotWithAppsGoneOrAdded(t *testing.T) {
	svc, st, now := newSnapshotTest(t)
	seedABC(t, st)
	h := LayoutDesktopHorizontal
	mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "b", Size: uikit.SizeL})
	mustSetAppearance(t, svc, "a", AppearancePatch{Name: strp("Alpha 2")})
	mustSetAppearance(t, svc, "c", AppearancePatch{Name: strp("Charlie 2")})
	sn := NewSnapshotter(svc, SnapshotEvery, SnapshotQuiet)
	mustCapture(t, svc, sn, now)
	snap := mustSnapshots(t, svc)[0]

	// An app is removed and another added after the snapshot; a third is renamed.
	if err := st.SoftDeleteApp(bg, "a", 99); err != nil {
		t.Fatal(err)
	}
	seedApp(t, st, "d", "Delta", 4)
	mustSetAppearance(t, svc, "c", AppearancePatch{Name: strp("Charlie 3")})

	r, err := svc.RestoreSnapshot(bg, ActorUser, snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	// a is left out, d is left alone, c gets its name back. The board would
	// look the same whether the layout is rewritten or not, so it is not.
	if targets := changeTargets(r.Result.Changes); strings.Join(targets, " ") != "app:app:c" {
		t.Fatalf("changes = %v", targets)
	}
	apps, _ := svc.HomeApps(bg)
	if len(apps) != 3 || apps[0].Name != "Bravo" || apps[1].Name != "Charlie 2" || apps[2].Name != "Delta" {
		t.Fatalf("apps = %+v", apps)
	}
	l := mustLayout(t, svc, h)
	if sizeOf(l.Items, "app:d") != uikit.SizeIcon || sizeOf(l.Items, "app:b") != uikit.SizeL {
		t.Fatalf("layout = %+v", l)
	}
	for _, it := range l.Items {
		if it.AppID == "a" {
			t.Fatal("the app that is gone is on the board")
		}
	}
	// Apps came and went, so the home screen is the snapshot with a
	// difference: it is not the snapshot, and nothing says it is.
	if r.Result.Snapshot.Current || r.Result.PreRestore.ID == snap.ID {
		t.Fatalf("result = %+v", r.Result.Snapshot)
	}
	if list := mustSnapshots(t, svc); len(list) != 2 {
		t.Fatalf("a restore must not add a snapshot of its own: %+v", list)
	}
}

func TestRestoreSnapshotOfTheCurrentStateChangesNothing(t *testing.T) {
	svc, st, now := newSnapshotTest(t)
	seedABC(t, st)
	mustTheme(t, svc, ThemePatch{Radius: intp(16)})
	sn := NewSnapshotter(svc, SnapshotEvery, SnapshotQuiet)
	mustCapture(t, svc, sn, now)
	snap := mustSnapshots(t, svc)[0]

	r, err := svc.RestoreSnapshot(bg, ActorUser, snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Result.Changes) != 0 || r.Result.Snapshot.ID != snap.ID || r.Result.PreRestore.ID != snap.ID || !r.Result.Snapshot.Current {
		t.Fatalf("result = %+v", r.Result)
	}
	if list := mustSnapshots(t, svc); len(list) != 1 || len(gotChanges(t, svc)) != 1 {
		t.Fatalf("restoring the current state wrote something: %+v", list)
	}
}

// With the table full, keeping the pre-restore snapshot can evict the very
// snapshot being restored. It is written back as what it was.
func TestRestoreSnapshotEvictedByItsOwnPreRestore(t *testing.T) {
	svc, st, now := newSnapshotTest(t)
	seedABC(t, st)
	sn := NewSnapshotter(svc, SnapshotEvery, SnapshotQuiet)
	for radius := 8; radius < 18; radius++ {
		mustTheme(t, svc, ThemePatch{Radius: intp(radius)})
		mustCapture(t, svc, sn, now)
	}
	oldest := mustSnapshots(t, svc)[9]
	// A state that is no snapshot yet: keeping it is what makes the table overflow.
	mustTheme(t, svc, ThemePatch{Radius: intp(20)})

	r, err := svc.RestoreSnapshot(bg, ActorUser, oldest.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Result.Snapshot; got.ID == oldest.ID || got.Hash != oldest.Hash || got.Origin != SnapshotOriginAuto || !got.Current {
		t.Fatalf("restored snapshot = %+v, was %+v", got, oldest)
	}
	if r.Result.PreRestore.Origin != SnapshotOriginPreRestore {
		t.Fatalf("pre-restore = %+v", r.Result.PreRestore)
	}
	after := mustSnapshots(t, svc)
	if len(after) != 10 {
		t.Fatalf("kept %d snapshots, want 10", len(after))
	}
	var restored, kept bool
	for _, s := range after {
		restored = restored || s.Hash == oldest.Hash && s.Current
		kept = kept || s.ID == r.Result.PreRestore.ID
		if storedState(t, svc, s.ID).Theme.Radius == 9 {
			t.Fatal("the snapshot that was next to go is still there")
		}
	}
	if !restored || !kept {
		t.Fatalf("after = %+v", after)
	}
}

func TestRestoreSnapshotRefusesWhatItCannot(t *testing.T) {
	svc, _, _ := newSnapshotTest(t)
	if _, err := svc.RestoreSnapshot(bg, ActorUser, "snp_nothere00"); errCode(err) != "snapshot_not_found" {
		t.Fatalf("unknown snapshot: %v", err)
	}
	if _, err := svc.RestoreSnapshot(bg, "nobody", "snp_x"); errCode(err) != "invalid_actor" {
		t.Fatalf("actor: %v", err)
	}
}

func TestSnapshotterRunTakesSnapshotsAndStops(t *testing.T) {
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	seedABC(t, st)
	// The real clock: a change counts as quiet a few milliseconds later.
	svc := New(Deps{Store: st}).UI
	sn := NewSnapshotter(svc, 10*time.Millisecond, 5*time.Millisecond)
	done := make(chan error, 1)
	ctx, stop := context.WithCancel(bg)
	defer stop()
	go func() { done <- sn.Run(ctx) }()

	mustTheme(t, svc, ThemePatch{Radius: intp(16)})
	deadline := time.Now().Add(3 * time.Second)
	for len(mustSnapshots(t, svc)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no snapshot within 3s")
		}
		time.Sleep(5 * time.Millisecond)
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop after its context was cancelled")
	}
}
