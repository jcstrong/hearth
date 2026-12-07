package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

func newWidgetTestSvc(t *testing.T) (*Services, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{
		Store:      st,
		DataDir:    dir,
		SelfListen: "127.0.0.1:7700",
		Prober:     fakeProber{58090: netprobe.Loopback, 5111: netprobe.Loopback, 5199: netprobe.Loopback},
		Tailnet:    newFakeTailnet("{}"),
		PortPool:   [2]int{8443, 8450},
		Now:        func() time.Time { return time.Unix(1000, 0) },
		NewKey:     func() string { return "testkey" },
	})
	return svc, st, dir
}

func TestWidgetDecoupledHostingAndPrune(t *testing.T) {
	svc, st, dir := newWidgetTestSvc(t)
	ctx := context.Background()

	// Seed a discovered link app (xiaomusic) with no /hearth/widget/* endpoint.
	if err := st.InsertApp(ctx, store.App{
		ID: "app-58090", HostID: "local", Name: "小爱音箱操控面板", Kind: "link", Source: "discovered",
		Owner: "user", Status: "active", Port: 58090,
		LocalURL: "http://127.0.0.1:58090/", RemoteURL: "https://ubuntu.tail.ts.net:58090/",
		URL: "https://ubuntu.tail.ts.net:58090/", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}

	// 1) Embed widget on link app with one-step placement.
	res, err := svc.UI.UpsertWidget(ctx, AgentActor("openclaw"), "app-58090", WidgetUpsertRequest{
		Name:      "player",
		Source:    WidgetSourceEmbed,
		Sizes:     []uikit.Size{uikit.SizeM},
		Refresh:   86400,
		Embed:     &WidgetEmbed{URL: "https://ubuntu.tail.ts.net:58090/static/default/index.html"},
		PlaceSize: uikit.SizeM,
	}, false)
	if err != nil {
		t.Fatalf("upsert embed: %v", err)
	}
	if res.ChangeID == "" || len(res.Result.Widgets) != 1 || res.PreviewURL != "" {
		t.Fatalf("res = %+v", res)
	}
	if got := res.Result.Widgets[0]; got.Source != WidgetSourceEmbed || got.Embed == nil || got.Embed.URL != "https://ubuntu.tail.ts.net:58090/static/default/index.html" {
		t.Fatalf("embed widget = %+v", got)
	}
	// Layout updated in the same call.
	lay, err := svc.UI.Layout(ctx, LayoutDesktopHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	if len(lay.Items) != 1 || lay.Items[0].AppID != "app-58090" || lay.Items[0].Size != uikit.SizeM {
		t.Fatalf("layout items = %+v", lay.Items)
	}

	// 2) Template widget on the same link app for size s.
	res, err = svc.UI.UpsertWidget(ctx, AgentActor("openclaw"), "app-58090", WidgetUpsertRequest{
		Name:     "summary",
		Source:   WidgetSourceTemplate,
		Sizes:    []uikit.Size{uikit.SizeS},
		Refresh:  3600,
		Template: &WidgetTemplate{Kind: "metric", DataURL: "http://127.0.0.1:58090/api/stats"},
	}, false)
	if err != nil {
		t.Fatalf("upsert template: %v", err)
	}
	if len(res.Result.Widgets) != 2 || res.PreviewURL != "http://127.0.0.1:7700/w/app-58090/summary?size=s&device=desktop&mode=light" {
		t.Fatalf("widgets = %+v, preview_url = %q", res.Result.Widgets, res.PreviewURL)
	}

	// 3) Hearth-hosted page widget on link app, uploading 4 versions to verify pruning to 3.
	for v := 1; v <= 4; v++ {
		res, err = svc.UI.UpsertWidget(ctx, AgentActor("openclaw"), "app-58090", WidgetUpsertRequest{
			Name:   "custom",
			Source: WidgetSourcePage,
			Sizes:  []uikit.Size{uikit.SizeL},
			HTML:   "<!doctype html><html><head></head><body><div class=\"w\">v" + string(rune('0'+v)) + "</div></body></html>",
		}, false)
		if err != nil {
			t.Fatalf("upload v%d: %v", v, err)
		}
		if res.PreviewURL != "http://127.0.0.1:7700/w/app-58090/custom?size=l&device=desktop&mode=light" {
			t.Fatalf("page preview_url = %q", res.PreviewURL)
		}
	}
	tgt, err := svc.UI.ResolveWidget(ctx, "app-58090", "custom")
	if err != nil {
		t.Fatalf("resolve hosted widget: %v", err)
	}
	if tgt.FilePath == "" || !strings.HasSuffix(tgt.FilePath, filepath.Join("widgets", "app-58090", "custom", "4", "index.html")) || tgt.AllowPopups {
		t.Fatalf("resolved target = %+v", tgt)
	}
	if _, err := os.Stat(tgt.FilePath); err != nil {
		t.Fatalf("hosted file missing: %v", err)
	}
	// Version 1 pruned from disk and DB, versions 2..4 retained.
	vs, err := st.Reads().WidgetVersions(ctx, "app-58090", "custom")
	if err != nil || len(vs) != 3 || vs[0].Version != 4 || vs[2].Version != 2 {
		t.Fatalf("versions after prune = %+v, err=%v", vs, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "widgets", "app-58090", "custom", "1")); !os.IsNotExist(err) {
		t.Fatalf("v1 dir should have been pruned, err=%v", err)
	}

	// 4) Remove widget and revert it back.
	rmRes, err := svc.UI.RemoveWidget(ctx, AgentActor("openclaw"), "app-58090", "custom", false)
	if err != nil {
		t.Fatalf("remove widget: %v", err)
	}
	if len(rmRes.Result.Widgets) != 2 {
		t.Fatalf("after remove widgets = %+v", rmRes.Result.Widgets)
	}
	if _, err := svc.UI.Revert(ctx, ActorUser, rmRes.ChangeID, false); err != nil {
		t.Fatalf("revert remove: %v", err)
	}
	if _, err := svc.UI.ResolveWidget(ctx, "app-58090", "custom"); err != nil {
		t.Fatalf("after revert, widget should resolve again: %v", err)
	}

	// 5) Self-embed is forbidden.
	if _, err := svc.UI.UpsertWidget(ctx, AgentActor("openclaw"), "app-58090", WidgetUpsertRequest{
		Name:   "self",
		Source: WidgetSourceEmbed,
		Sizes:  []uikit.Size{uikit.SizeXL},
		Embed:  &WidgetEmbed{URL: "http://127.0.0.1:7700/"},
	}, false); errCode(err) != "embed_self_forbidden" {
		t.Fatalf("self embed code = %s, want embed_self_forbidden", errCode(err))
	}

	// 6) Deleting app cascades hosted files and widget rows.
	if _, err := svc.Apps.Delete(ctx, "app-58090"); err != nil {
		t.Fatalf("delete app: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "widgets", "app-58090")); !os.IsNotExist(err) {
		t.Fatalf("hosted widget dir should be cleaned on app delete, err=%v", err)
	}
}

func TestDuplicateInterceptionOnPublishAndAddLink(t *testing.T) {
	svc, st, _ := newWidgetTestSvc(t)
	ctx := context.Background()

	// Seed existing discovered app on port 58090 and unadopted candidate on port 5111.
	if err := st.InsertApp(ctx, store.App{
		ID: "app-58090", HostID: "local", Name: "小爱音箱", Kind: "link", Source: "discovered",
		Owner: "user", Status: "active", Port: 58090,
		LocalURL: "http://127.0.0.1:58090/", RemoteURL: "https://ubuntu.tail.ts.net:58090/",
		URL: "https://ubuntu.tail.ts.net:58090/", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertCandidates(ctx, 1000, []store.CandidateRow{{
		ID: "port:5111", Source: "port", Port: 5111, Bind: "loopback",
		Name: "进京证", LocalURL: "http://127.0.0.1:5111/", URL: "http://192.168.1.5:5111/",
	}}); err != nil {
		t.Fatal(err)
	}

	// Publish hitting existing app port is rejected with app_id + widget_set hint.
	_, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Fake Xiao", ID: "fake-xiao", Port: 58090, NoExpose: true})
	if errCode(err) != "app_already_exists_for_port" || !strings.Contains(fixHint(err), "app-58090") || !strings.Contains(fixHint(err), "widget_set") {
		t.Fatalf("publish dup port err = %v (hint=%q)", err, fixHint(err))
	}

	// Publish hitting unadopted loopback port candidate smoothly takes over the candidate.
	pubRes, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Fake JJZ", ID: "fake-jjz", Port: 5111, NoExpose: true})
	if err != nil || pubRes.NotifyKey == "" {
		t.Fatalf("publish takeover loopback candidate err = %v, res = %+v", err, pubRes)
	}
	candsAfter, _ := svc.Discovery.Candidates(ctx)
	for _, c := range candsAfter {
		if c.ID == "port:5111" && c.AppID != "fake-jjz" {
			t.Fatalf("taken-over candidate port:5111 app_id = %q, want fake-jjz", c.AppID)
		}
	}

	// AddLink hitting existing app's subpath or loopback port is rejected.
	for _, u := range []string{
		"https://ubuntu.tail.ts.net:58090/",
		"https://ubuntu.tail.ts.net:58090/static/default/index.html",
		"http://127.0.0.1:58090/static/default/index.html",
	} {
		_, err = svc.Apps.AddLink(ctx, AgentActor("openclaw"), NewLinkApp{Name: "Xiao", URL: u})
		if errCode(err) != "app_already_exists_for_url" || !strings.Contains(fixHint(err), "app-58090") {
			t.Fatalf("AddLink(%s) err = %v (hint=%q)", u, err, fixHint(err))
		}
	}

	// AddLink hitting an unadopted candidate is rejected.
	if err := st.UpsertCandidates(ctx, 1000, []store.CandidateRow{{
		ID: "port:5112", Source: "port", Port: 5112, Bind: "loopback",
		Name: "Unadopted", LocalURL: "http://127.0.0.1:5112/", URL: "http://192.168.1.5:5112/",
	}}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Apps.AddLink(ctx, AgentActor("openclaw"), NewLinkApp{Name: "JJZ", URL: "http://192.168.1.5:5112/"})
	if errCode(err) != "candidate_exists_for_url" || !strings.Contains(fixHint(err), "port:5112") {
		t.Fatalf("AddLink candidate err = %v (hint=%q)", err, fixHint(err))
	}

	// A port merged into a candidate (alt_ports) blocks a duplicate the same way.
	if err := st.UpsertCandidates(ctx, 1001, []store.CandidateRow{{
		ID: "docker:plex:32400", Source: "docker", Port: 32400, AltPorts: []int{32469}, Bind: "all",
		Name: "Plex", LocalURL: "http://127.0.0.1:32400/",
	}}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Apps.Publish(ctx, PublishRequest{Name: "Fake Plex", ID: "fake-plex", Port: 32469, NoExpose: true})
	if errCode(err) != "candidate_exists_for_port" || !strings.Contains(fixHint(err), "docker:plex:32400") {
		t.Fatalf("publish on a merged candidate port err = %v (hint=%q)", err, fixHint(err))
	}
	_, err = svc.Apps.AddLink(ctx, AgentActor("openclaw"), NewLinkApp{Name: "Plex dup", URL: "http://127.0.0.1:32469/"})
	if errCode(err) != "candidate_exists_for_url" || !strings.Contains(fixHint(err), "docker:plex:32400") {
		t.Fatalf("AddLink on a merged candidate port err = %v (hint=%q)", err, fixHint(err))
	}

	// Distinct subpaths on standard HTTPS port 443 are allowed.
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Repo A", URL: "https://github.com/org/a"}); err != nil {
		t.Fatalf("repo a: %v", err)
	}
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Repo B", URL: "https://github.com/org/b"}); err != nil {
		t.Fatalf("repo b: %v", err)
	}
}
