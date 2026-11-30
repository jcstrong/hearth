package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

var bg = context.Background()

// newUITest opens a fresh database and returns the UI service on top of it.
func newUITest(t *testing.T) (*UIService, *store.Store) {
	t.Helper()
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{Store: st, Now: func() time.Time { return time.Unix(2000, 0) }})
	return svc.UI, st
}

// seedApp inserts an app; created orders it among the others.
func seedApp(t *testing.T, st *store.Store, id, name string, created int64) {
	t.Helper()
	err := st.InsertApp(bg, store.App{
		ID: id, HostID: "local", Name: name, Kind: "app", Owner: "tester", Source: "cli", Status: "active",
		LocalURL: "http://127.0.0.1:8000", NotifyKey: "SECRETKEYVALUE-" + id, CreatedAt: created, UpdatedAt: created,
	})
	if err != nil {
		t.Fatal(err)
	}
}

// seedABC adds apps a, b, c named "Alpha", "Bravo", "Charlie".
func seedABC(t *testing.T, st *store.Store) {
	t.Helper()
	seedApp(t, st, "a", "Alpha", 1)
	seedApp(t, st, "b", "Bravo", 2)
	seedApp(t, st, "c", "Charlie", 3)
}

func errCode(err error) string {
	var he *herr.Error
	if errors.As(err, &he) {
		return he.Code
	}
	if err == nil {
		return "<nil>"
	}
	return "<not herr: " + err.Error() + ">"
}

func fixHint(err error) string {
	var he *herr.Error
	if errors.As(err, &he) {
		return he.FixHint
	}
	return ""
}

func keys(items []uikit.Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Key
	}
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sizeOf(items []uikit.Item, key string) uikit.Size {
	for _, it := range items {
		if it.Key == key {
			return it.Size
		}
	}
	return ""
}

func appItem(id string, s uikit.Size) uikit.Item {
	return uikit.Item{Key: uikit.AppKey(id), Kind: uikit.KindApp, AppID: id, Size: s}
}

func intp(i int) *int { return &i }

func strp(s string) *string { return &s }

func mustLayout(t *testing.T, svc *UIService, id LayoutID) Layout {
	t.Helper()
	l, err := svc.Layout(bg, id)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func mustOp(t *testing.T, svc *UIService, id LayoutID, op LayoutOp) WriteResult[Layout] {
	t.Helper()
	r, err := svc.LayoutOp(bg, ActorUser, id, op, false)
	if err != nil {
		t.Fatalf("op %+v: %v", op, err)
	}
	return r
}

func mustTheme(t *testing.T, svc *UIService, patch ThemePatch) WriteResult[Theme] {
	t.Helper()
	r, err := svc.SetTheme(bg, ActorUser, patch, false)
	if err != nil {
		t.Fatalf("set theme %+v: %v", patch, err)
	}
	return r
}

// goodPalette is a scheme that passes ValidatePalette.
func goodPalette(id string) uikit.Palette {
	return uikit.Palette{ID: id, Name: "测试色", Kind: uikit.KindScheme,
		Neutral: uikit.Neutral{Hue: 200, Chroma: 0.005},
		Accent:  &uikit.Accent{Hue: 200, Chroma: 0.07, LightL: 0.47, DarkL: 0.82}}
}
