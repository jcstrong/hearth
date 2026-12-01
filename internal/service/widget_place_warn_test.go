package service

import (
	"context"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

const placeWarnPage = `<!doctype html><html><head><style>.w{display:flex;color:var(--t1);min-width:0}</style></head><body><div class="w">hi</div></body></html>`

// On a dry run the layout op still sees the store without this write: the
// size warning it computes is stale when the write itself registers the
// placed size, and must not surface.
func TestPlaceSizeWarningFollowsTheWrite(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newWidgetTestSvc(t)
	if err := st.InsertApp(ctx, store.App{
		ID: "app-58090", HostID: "local", Name: "设备面板", Kind: "link", Source: "discovered",
		Owner: "user", Status: "active", Port: 58090, LocalURL: "http://127.0.0.1:58090/",
		CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	res, err := svc.UI.UpsertWidget(ctx, AgentActor("openclaw"), "app-58090", WidgetUpsertRequest{
		Name: "status", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeM},
		Refresh: 60, HTML: placeWarnPage, PlaceSize: uikit.SizeM,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "放大图标占位") {
			t.Fatalf("stale size warning on a dry run that registers the size: %v", res.Warnings)
		}
	}
}

// A --place-size that moves nothing says the position did not change, not
// the generic no-change line that would contradict the applied change_id;
// the generic line stays for a write that really changed nothing.
func TestPlaceSizeUnchangedNote(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newWidgetTestSvc(t)
	if err := st.InsertApp(ctx, store.App{
		ID: "app-58090", HostID: "local", Name: "设备面板", Kind: "link", Source: "discovered",
		Owner: "user", Status: "active", Port: 58090, LocalURL: "http://127.0.0.1:58090/",
		CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	first, err := svc.UI.UpsertWidget(ctx, AgentActor("openclaw"), "app-58090", WidgetUpsertRequest{
		Name: "status", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeM},
		Refresh: 60, HTML: placeWarnPage, PlaceSize: uikit.SizeM,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if first.ChangeID == "" {
		t.Fatalf("first write should record a change: %+v", first.Warnings)
	}
	// Same declaration again, page included (a new version): the widget
	// write changes, the position does not.
	second, err := svc.UI.UpsertWidget(ctx, AgentActor("openclaw"), "app-58090", WidgetUpsertRequest{
		Name: "status", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeM},
		Refresh: 60, HTML: placeWarnPage, PlaceSize: uikit.SizeM,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range second.Warnings {
		if w == placeSizeUnchangedWarning {
			found = true
		}
		if w == noChangeWarning {
			t.Fatalf("the position note must not be the generic no-change: %v", second.Warnings)
		}
	}
	if !found {
		t.Fatalf("unchanged position not noted: %v", second.Warnings)
	}
	// A write that changes nothing (no page sent, the installed one kept)
	// keeps the generic note.
	third, err := svc.UI.UpsertWidget(ctx, AgentActor("openclaw"), "app-58090", WidgetUpsertRequest{
		Name: "status", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeM},
		Refresh: 60,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	generic := false
	for _, w := range third.Warnings {
		generic = generic || w == noChangeWarning
	}
	if !generic {
		t.Fatalf("a no-change write should say so: %v", third.Warnings)
	}
}
