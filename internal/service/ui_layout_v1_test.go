package service

import (
	"regexp"
	"testing"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// instItem is one extra instance of an app: key "app:<id>#<suffix>".
func instItem(id, suffix string, s uikit.Size) uikit.Item {
	return uikit.Item{Key: uikit.AppKey(id) + "#" + suffix, Kind: uikit.KindApp, AppID: id, Size: s}
}

func mustSave(t *testing.T, svc *UIService, id LayoutID, items []uikit.Item, hidden []string) {
	t.Helper()
	if err := saveItems(t, svc, id, items, hidden); err != nil {
		t.Fatal(err)
	}
}

// saveItems saves against whatever version the layout is at right now.
func saveItems(t *testing.T, svc *UIService, id LayoutID, items []uikit.Item, hidden []string) error {
	t.Helper()
	l, err := svc.Layout(bg, id)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.SaveLayout(bg, ActorUser, id, SaveLayoutReq{BaseVersion: l.Version, Items: items, Hidden: hidden})
	return err
}

func TestLayoutKeyRulesV1(t *testing.T) {
	svc, st := newUITest(t)
	seedApp(t, st, "a", "Alpha", 1)
	tests := []struct {
		name  string
		items []uikit.Item
		want  string
	}{
		{"instance suffix ok", []uikit.Item{appItem("a", uikit.SizeM), instItem("a", "k3m9q2x7", uikit.SizeIcon)}, ""},
		{"uppercase suffix", []uikit.Item{instItem("a", "K3M9Q2X7", uikit.SizeIcon)}, "invalid_layout"},
		{"short suffix", []uikit.Item{instItem("a", "short", uikit.SizeIcon)}, "invalid_layout"},
		{"suffix of another app", []uikit.Item{{Key: "app:b#k3m9q2x7", Kind: uikit.KindApp, AppID: "a", Size: uikit.SizeIcon}}, "invalid_layout"},
		{"no separator", []uikit.Item{{Key: "app:ax", Kind: uikit.KindApp, AppID: "a", Size: uikit.SizeIcon}}, "invalid_layout"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := saveItems(t, svc, LayoutDesktopHorizontal, tc.items, nil)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("unexpected error %v", err)
				}
				return
			}
			if errCode(err) != tc.want {
				t.Fatalf("err = %v, want %s", err, tc.want)
			}
			if tc.name == "uppercase suffix" || tc.name == "short suffix" || tc.name == "suffix of another app" {
				if got := fixHint(err); got != `an app item key is "app:<app_id>" or "app:<app_id>#<8 of a-z0-9>"` {
					t.Fatalf("fix_hint = %q", got)
				}
			}
		})
	}
}

func TestPlaceNewInstance(t *testing.T) {
	svc, st := newUITest(t)
	seedApp(t, st, "a", "Alpha", 1)
	seedApp(t, st, "b", "Bravo", 2)
	h := LayoutDesktopHorizontal

	// ① a new instance lands at the index with the given size and a fresh key.
	r := mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "a", NewInstance: true, Index: intp(0), Size: uikit.SizeS})
	got := keys(r.Result.Items)
	if len(got) != 3 || !regexp.MustCompile(`^app:a#[a-z0-9]{8}$`).MatchString(got[0]) || got[1] != "app:a" || got[2] != "app:b" {
		t.Fatalf("items = %v", got)
	}
	if sizeOf(r.Result.Items, got[0]) != uikit.SizeS || sizeOf(r.Result.Items, "app:a") != uikit.SizeIcon {
		t.Fatalf("sizes = %+v", r.Result.Items)
	}
	if s := mustChangeSummary(t, svc, r.ChangeID); s != "再放置一个 Alpha" {
		t.Fatalf("summary = %q", s)
	}

	// ② a hidden app (no instance) gets its base key back and leaves hidden.
	r = mustOp(t, svc, h, LayoutOp{Op: "remove", AppID: "b"})
	if !sameStrings(r.Result.Hidden, []string{"b"}) {
		t.Fatalf("hidden = %v", r.Result.Hidden)
	}
	r = mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "b", NewInstance: true})
	got = keys(r.Result.Items)
	if !regexp.MustCompile(`^app:b$`).MatchString(got[len(got)-1]) || len(r.Result.Hidden) != 0 {
		t.Fatalf("items = %v hidden = %v", got, r.Result.Hidden)
	}
}

func TestRemoveInstance(t *testing.T) {
	svc, st := newUITest(t)
	seedApp(t, st, "a", "Alpha", 1)
	seedApp(t, st, "b", "Bravo", 2)
	h := LayoutDesktopHorizontal
	mustSave(t, svc, h, []uikit.Item{appItem("a", uikit.SizeM), instItem("a", "aaaa1111", uikit.SizeIcon), appItem("b", uikit.SizeIcon)}, nil)

	// ① removing one of two instances leaves hidden untouched.
	r := mustOp(t, svc, h, LayoutOp{Op: "remove", Key: "app:a#aaaa1111"})
	if !sameStrings(keys(r.Result.Items), []string{"app:a", "app:b"}) || len(r.Result.Hidden) != 0 {
		t.Fatalf("remove instance = %+v", r.Result)
	}
	if s := mustChangeSummary(t, svc, r.ChangeID); s != "移除 Alpha" {
		t.Fatalf("summary = %q", s)
	}

	// ② removing the last instance hides the app.
	r = mustOp(t, svc, h, LayoutOp{Op: "remove", Key: "app:a"})
	if !sameStrings(keys(r.Result.Items), []string{"app:b"}) || !sameStrings(r.Result.Hidden, []string{"a"}) {
		t.Fatalf("remove last = %+v", r.Result)
	}

	// ③ a bare app_id removes the first instance in list order.
	mustSave(t, svc, h, []uikit.Item{instItem("a", "aaaa1111", uikit.SizeIcon), appItem("a", uikit.SizeM), appItem("b", uikit.SizeIcon)}, nil)
	r = mustOp(t, svc, h, LayoutOp{Op: "remove", AppID: "a"})
	if !sameStrings(keys(r.Result.Items), []string{"app:a", "app:b"}) || len(r.Result.Hidden) != 0 {
		t.Fatalf("remove by app_id = %+v", r.Result)
	}
}

func TestResizeFirstInstance(t *testing.T) {
	svc, st := newUITest(t)
	seedApp(t, st, "a", "Alpha", 1)
	h := LayoutDesktopHorizontal
	mustSave(t, svc, h, []uikit.Item{instItem("a", "aaaa1111", uikit.SizeIcon), appItem("a", uikit.SizeIcon)}, nil)
	r := mustOp(t, svc, h, LayoutOp{Op: "resize", AppID: "a", Size: uikit.SizeM})
	if sizeOf(r.Result.Items, "app:a#aaaa1111") != uikit.SizeM || sizeOf(r.Result.Items, "app:a") != uikit.SizeIcon {
		t.Fatalf("resize = %+v", r.Result.Items)
	}
}

func TestBeforeAfterBareID(t *testing.T) {
	svc, st := newUITest(t)
	seedApp(t, st, "a", "Alpha", 1)
	seedApp(t, st, "b", "Bravo", 2)
	seedApp(t, st, "c", "Charlie", 3)
	h := LayoutDesktopHorizontal
	mustSave(t, svc, h, []uikit.Item{appItem("b", uikit.SizeIcon), instItem("a", "aaaa1111", uikit.SizeIcon), appItem("a", uikit.SizeIcon)}, nil)
	// "a" means the first instance of a in list order: app:a#aaaa1111.
	r := mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "c", Before: "a"})
	got := keys(r.Result.Items)
	if !sameStrings(got, []string{"app:b", "app:c", "app:a#aaaa1111", "app:a"}) {
		t.Fatalf("items = %v", got)
	}
}

func TestEffectiveMulti(t *testing.T) {
	svc, st := newUITest(t)
	seedApp(t, st, "a", "Alpha", 1)
	seedApp(t, st, "b", "Bravo", 2)
	h := LayoutDesktopHorizontal
	mustSave(t, svc, h, []uikit.Item{appItem("a", uikit.SizeM), instItem("a", "aaaa1111", uikit.SizeIcon), appItem("b", uikit.SizeIcon)}, nil)

	l := mustLayout(t, svc, h)
	if !sameStrings(keys(l.Items), []string{"app:a", "app:a#aaaa1111", "app:b"}) {
		t.Fatalf("effective dropped an instance: %v", keys(l.Items))
	}
	if err := st.SoftDeleteApp(bg, "a", 9); err != nil {
		t.Fatal(err)
	}
	l = mustLayout(t, svc, h)
	if !sameStrings(keys(l.Items), []string{"app:b"}) {
		t.Fatalf("after delete = %v", keys(l.Items))
	}
}

func TestSaveLayoutMulti(t *testing.T) {
	svc, st := newUITest(t)
	seedApp(t, st, "a", "Alpha", 1)
	h := LayoutDesktopHorizontal

	r, err := svc.SaveLayout(bg, ActorUser, h, SaveLayoutReq{
		Items: []uikit.Item{appItem("a", uikit.SizeM), instItem("a", "aaaa1111", uikit.SizeIcon)},
	})
	if err != nil || r.Status != "applied" {
		t.Fatalf("save = %+v, %v", r, err)
	}
	// Duplicate keys are rejected even when one carries a suffix.
	err = saveItems(t, svc, h, []uikit.Item{instItem("a", "aaaa1111", uikit.SizeM), instItem("a", "aaaa1111", uikit.SizeIcon)}, nil)
	if errCode(err) != "invalid_layout" {
		t.Fatalf("duplicate key: %v", err)
	}
}

func TestNewInstanceKeyRules(t *testing.T) {
	items := []uikit.Item{appItem("a", uikit.SizeIcon), instItem("a", "aaaa1111", uikit.SizeIcon)}
	if k := newInstanceKey("a", items); !regexp.MustCompile(`^app:a#[a-z0-9]{8}$`).MatchString(k) || k == "app:a#aaaa1111" {
		t.Fatalf("key = %q", k)
	}
	if k := newInstanceKey("b", items); k != "app:b" {
		t.Fatalf("first block key = %q", k)
	}
}

func TestPlaceSizeWarning(t *testing.T) {
	// M4 TS2 回传 6.1: the hint must follow the app's widget declaration, not
	// fire for every non-icon size.
	svc, st := newUITest(t)
	seedApp(t, st, "bare", "Bare", 1)
	if err := st.InsertApp(bg, store.App{
		ID: "wd", HostID: "local", Name: "Widget Demo", Kind: "app", Owner: "tester", Source: "cli", Status: "active",
		LocalURL: "http://127.0.0.1:8001", CreatedAt: 2, UpdatedAt: 2,
		Widgets: `[{"name":"status","sizes":["s","m"],"refresh":0}]`,
	}); err != nil {
		t.Fatal(err)
	}
	h := LayoutDesktopHorizontal

	// a declared size places silently
	r := mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "wd", NewInstance: true, Size: uikit.SizeM})
	if len(r.Warnings) != 0 {
		t.Fatalf("warnings = %v, want none", r.Warnings)
	}
	// an app without widgets falls back to the enlarged-icon hint
	r = mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "bare", NewInstance: true, Size: uikit.SizeM})
	if len(r.Warnings) != 1 || r.Warnings[0] != "该应用没有 m 尺寸组件，将显示为放大图标占位" {
		t.Fatalf("warnings = %v", r.Warnings)
	}
	// resize follows the same rule
	r = mustOp(t, svc, h, LayoutOp{Op: "resize", Key: "app:wd", Size: uikit.SizeL})
	if len(r.Warnings) != 1 || r.Warnings[0] != "该应用没有 l 尺寸组件，将显示为放大图标占位" {
		t.Fatalf("warnings = %v, want the l hint", r.Warnings)
	}
	r = mustOp(t, svc, h, LayoutOp{Op: "resize", Key: "app:wd", Size: uikit.SizeS})
	if len(r.Warnings) != 0 {
		t.Fatalf("warnings = %v, want none", r.Warnings)
	}
}
