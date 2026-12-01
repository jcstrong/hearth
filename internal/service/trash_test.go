package service

import (
	"testing"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// A deleted app is listed under 已删除 with what the delete left of it, and
// Restore brings it back as it was: the same id, an access port again, and
// without the widget pages Hearth hosted for it.
func TestRestore(t *testing.T) {
	svc := newLanSvc(t, nil)
	st := svc.Apps.d.Store
	link, err := svc.Apps.AddLink(bg, ActorUser, NewLinkApp{Name: "Local", URL: "http://127.0.0.1:5199/"})
	if err != nil {
		t.Fatal(err)
	}
	sizes := []uikit.Size{"s"}
	decls := []WidgetDecl{
		{Name: "hosted", Source: WidgetSourcePage, Sizes: sizes, Refresh: 0, Page: &WidgetPage{Hosting: WidgetHostingHearth, Version: 1}},
		{Name: "own", Source: WidgetSourcePage, Sizes: sizes, Refresh: 0, Page: &WidgetPage{Entry: "panel.html"}},
		{Name: "embed", Source: WidgetSourceEmbed, Sizes: sizes, Refresh: 0, Embed: &WidgetEmbed{URL: "http://127.0.0.1:5199/panel"}},
	}
	if err := st.WithTx(bg, func(tx *store.Tx) error {
		m, err := tx.AppMeta(bg, link.ID)
		if err != nil {
			return err
		}
		m.Widgets = marshalDecls(decls)
		return tx.PutAppMeta(bg, link.ID, m, 2)
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertApp(bg, store.App{ID: "other", HostID: "local", Name: "Other", Kind: "link", Owner: "user", Source: "manual", Status: "active", URL: "http://example.com/", CreatedAt: 3, UpdatedAt: 3}); err != nil {
		t.Fatal(err)
	}

	// ① only what is deleted is restored
	if _, err := svc.Apps.Restore(bg, "nope"); errCode(err) != "app_not_found" {
		t.Fatalf("① nope err = %v", err)
	}
	if _, err := svc.Apps.Restore(bg, "other"); errCode(err) != "app_not_found" {
		t.Fatalf("① live err = %v", err)
	}

	// ② after the delete the app is listed with what it kept, without its port
	if _, err := svc.Apps.Delete(bg, link.ID); err != nil {
		t.Fatal(err)
	}
	if rows := lanRows(t, st); len(rows) != 0 {
		t.Fatalf("② the deleted app still holds a port: %+v", rows)
	}
	gone, err := svc.UI.DeletedApps(bg)
	if err != nil || len(gone) != 1 {
		t.Fatalf("② deleted = %+v err = %v", gone, err)
	}
	if d := gone[0]; d.ID != link.ID || d.Name != "Local" || d.Kind != "link" || d.LanPort != 0 || d.DeletedAt != 1000*1000 || len(d.Widgets) != 3 {
		t.Fatalf("② entry = %+v", d)
	}
	if one, err := svc.UI.DeletedApp(bg, link.ID); err != nil || one.ID != link.ID {
		t.Fatalf("② one = %+v err = %v", one, err)
	}
	if _, err := svc.UI.DeletedApp(bg, "other"); errCode(err) != "app_not_found" {
		t.Fatalf("② one live err = %v", err)
	}

	// ③ restore: live again under the same id, the lowest port, the hosted page gone
	app, err := svc.Apps.Restore(bg, link.ID)
	if err != nil {
		t.Fatal(err)
	}
	if app.ID != link.ID || app.Kind != "link" || app.Source != "manual" {
		t.Fatalf("③ app = %+v", app)
	}
	if rows := lanRows(t, st); len(rows) != 1 || rows[0].AppID != link.ID || rows[0].RemotePort != 8500 {
		t.Fatalf("③ ports = %+v", rows)
	}
	if gone, err := svc.UI.DeletedApps(bg); err != nil || len(gone) != 0 {
		t.Fatalf("③ still listed: %+v err = %v", gone, err)
	}
	h, err := svc.UI.HomeApp(bg, link.ID)
	if err != nil {
		t.Fatal(err)
	}
	if h.LanPort != 8500 || len(h.Widgets) != 2 || h.Widgets[0].Name != "own" || h.Widgets[1].Name != "embed" {
		t.Fatalf("③ home app = %+v", h.Widgets)
	}
	// restoring what is live now is refused
	if _, err := svc.Apps.Restore(bg, link.ID); errCode(err) != "app_not_found" {
		t.Fatalf("③ restore twice err = %v", err)
	}

	// ④ delete it again and it is back on the list
	if _, err := svc.Apps.Delete(bg, link.ID); err != nil {
		t.Fatal(err)
	}
	if gone, err := svc.UI.DeletedApps(bg); err != nil || len(gone) != 1 || gone[0].ID != link.ID {
		t.Fatalf("④ deleted = %+v err = %v", gone, err)
	}
}

// Deleting a candidate stores the app it would have become under 已删除,
// linked to it: no port is taken, the service leaves 发现, and adopting it
// again brings the stored app back.
func TestDeleteCandidate(t *testing.T) {
	var now int64 = 1763100000000
	svc, st := newDiscSvc(t, &fakeSource{}, newFakeTailnet(""), fakeDiscIcons{}, &now)
	svc.Discovery.d.Prober = fakeProber{}
	immich := store.CandidateRow{
		ID: "docker:immich_server:2283", Source: "docker", Port: 2283, Bind: "all",
		Name: "Immich", Title: "Immich", Container: "immich_server",
		Image: "ghcr.io/immich-app/immich-server:release", IconSlug: "immich",
		URL: "http://box.tailnet-name.ts.net:2283/", LocalURL: "http://127.0.0.1:2283/",
	}
	kept := store.CandidateRow{ID: "port:8080", Source: "port", Port: 8080, Bind: "loopback", Name: "Admin", LocalURL: "http://127.0.0.1:8080/"}
	if err := st.UpsertCandidates(bg, now, []store.CandidateRow{immich, kept}); err != nil {
		t.Fatal(err)
	}

	// ① the delete
	app, err := svc.Discovery.DeleteCandidate(bg, ActorUser, immich.ID)
	if err != nil {
		t.Fatal(err)
	}
	if app.ID != "immich" || app.Kind != "link" || app.Source != "discovered" || app.URL != immich.URL ||
		app.LocalURL != immich.LocalURL || app.Port != 2283 || app.Container != "immich_server" || app.IconSlug != "immich" {
		t.Fatalf("① app = %+v", app)
	}
	if _, err := st.GetApp(bg, "immich"); err != store.ErrNotFound {
		t.Fatalf("① the app is live: %v", err)
	}
	if raw, err := st.Reads().AppIconDefAny(bg, "immich"); err != nil || raw != `{"src":"lib:immich"}` {
		t.Fatalf("① icon def = %q err = %v", raw, err)
	}
	if row, err := st.Reads().GetCandidate(bg, immich.ID); err != nil || row.AppID != "immich" {
		t.Fatalf("① candidate = %+v err = %v", row, err)
	}
	if rows := lanRows(t, st); len(rows) != 0 {
		t.Fatalf("① a deleted candidate holds a port: %+v", rows)
	}
	cands, err := svc.Discovery.Candidates(bg)
	if err != nil || len(cands) != 1 || cands[0].ID != kept.ID {
		t.Fatalf("① candidates = %+v err = %v", cands, err)
	}
	gone, err := svc.UI.DeletedApps(bg)
	if err != nil || len(gone) != 1 {
		t.Fatalf("① deleted = %+v err = %v", gone, err)
	}
	if d := gone[0]; d.ID != "immich" || d.Name != "Immich" || d.Source != "discovered" || d.Container != "immich_server" || d.DeletedAt != now {
		t.Fatalf("① entry = %+v", d)
	}

	// ② what cannot be deleted: twice, a live app's candidate, a gone or unknown one
	if _, err := svc.Discovery.DeleteCandidate(bg, ActorUser, immich.ID); errCode(err) != "candidate_deleted" {
		t.Fatalf("② twice err = %v", err)
	}
	if _, err := svc.Discovery.DeleteCandidate(bg, ActorUser, "nope"); errCode(err) != "candidate_not_found" {
		t.Fatalf("② nope err = %v", err)
	}
	if _, err := svc.Discovery.DeleteCandidate(bg, "agent:Bad Name", kept.ID); errCode(err) != "invalid_actor" {
		t.Fatalf("② actor err = %v", err)
	}
	if _, err := svc.Discovery.Adopt(bg, ActorUser, kept.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Discovery.DeleteCandidate(bg, ActorUser, kept.ID); errCode(err) != "candidate_adopted" {
		t.Fatalf("② adopted err = %v", err)
	}

	// ③ adopting the deleted candidate again brings the stored app back
	back, err := svc.Discovery.Adopt(bg, ActorUser, immich.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.ID != "immich" || back.Container != "immich_server" {
		t.Fatalf("③ back = %+v", back)
	}
	if gone, err := svc.UI.DeletedApps(bg); err != nil || len(gone) != 0 {
		t.Fatalf("③ still listed: %+v err = %v", gone, err)
	}
	if cands, err := svc.Discovery.Candidates(bg); err != nil || len(cands) != 2 {
		t.Fatalf("③ candidates = %+v err = %v", cands, err)
	}
	if _, err := svc.Discovery.DeleteCandidate(bg, ActorUser, immich.ID); errCode(err) != "candidate_adopted" {
		t.Fatalf("③ live again err = %v", err)
	}

	// ④ the day's purge leaves the deleted candidate alone: its app keeps the link
	if err := st.UpsertCandidates(bg, now+1000, []store.CandidateRow{kept}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apps.Delete(bg, "immich"); err != nil {
		t.Fatal(err)
	}
	if n, err := st.DeleteStaleCandidates(bg, now+10_000); err != nil || n != 0 {
		t.Fatalf("④ purged %d err = %v", n, err)
	}
	if cands, err := svc.Discovery.Candidates(bg); err != nil || len(cands) != 1 || cands[0].ID != kept.ID {
		t.Fatalf("④ candidates = %+v err = %v", cands, err)
	}
}
