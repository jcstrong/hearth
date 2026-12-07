package store

import (
	"context"
	"errors"
	"testing"
)

func candidateRow(id string, port int, name string) CandidateRow {
	return CandidateRow{ID: id, Source: "port", Port: port, Bind: "loopback", Name: name,
		LocalURL: "http://127.0.0.1:" + itoa(port) + "/"}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func TestCandidatesStore(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	t1, t2, t3 := int64(1000), int64(2000), int64(3000)

	// first scan: two rows
	bravo := candidateRow("port:2", 2, "Bravo")
	alpha := candidateRow("port:1", 1, "Alpha")
	if err := st.UpsertCandidates(ctx, t1, []CandidateRow{bravo, alpha}); err != nil {
		t.Fatal(err)
	}
	got, err := st.Reads().ListCandidates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "port:1" || got[1].ID != "port:2" {
		t.Fatalf("list = %+v, want Alpha then Bravo (by name)", got)
	}
	if got[0].FirstSeen != t1 || got[0].LastSeen != t1 {
		t.Fatalf("first scan stamps = %+v", got[0])
	}

	// stamp after the insert
	if c, max, adopted, _ := st.Reads().CandidatesStamp(ctx); c != 2 || max != t1 || adopted != 0 {
		t.Fatalf("stamp = %d/%d/%d, want 2/%d/0", c, max, adopted, t1)
	}

	// second scan: alpha returns with a new title; first_seen is preserved
	alpha2 := alpha
	alpha2.Title = "New Title"
	alpha2.FirstSeen = t2 // upsert must ignore this
	if err := st.UpsertCandidates(ctx, t2, []CandidateRow{alpha2}); err != nil {
		t.Fatal(err)
	}
	row, err := st.Reads().GetCandidate(ctx, "port:1")
	if err != nil {
		t.Fatal(err)
	}
	if row.FirstSeen != t1 || row.LastSeen != t2 || row.Title != "New Title" || row.Gone {
		t.Fatalf("after rescan = %+v", row)
	}

	// adoption links the candidate; a later rescan without a new app_id keeps it
	if err := st.WithTx(ctx, func(tx *Tx) error { return tx.SetCandidateApp(ctx, "port:1", "alpha-app") }); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertCandidates(ctx, t3, []CandidateRow{alpha2, bravo}); err != nil {
		t.Fatal(err)
	}
	if row, _ = st.Reads().GetCandidate(ctx, "port:1"); row.AppID != "alpha-app" {
		t.Fatalf("app_id after rescan = %q, want alpha-app", row.AppID)
	}
	if c, max, adopted, _ := st.Reads().CandidatesStamp(ctx); c != 2 || max != t3 || adopted != 1 {
		t.Fatalf("stamp after adopt = %d/%d/%d, want 2/%d/1", c, max, adopted, t3)
	}

	// adopt bravo, then a scan without it: gone, delisted, but app_id kept
	if err := st.WithTx(ctx, func(tx *Tx) error { return tx.SetCandidateApp(ctx, "port:2", "bravo-app") }); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertCandidates(ctx, t3+1, []CandidateRow{alpha2}); err != nil {
		t.Fatal(err)
	}
	if row, _ = st.Reads().GetCandidate(ctx, "port:2"); !row.Gone || row.AppID != "bravo-app" {
		t.Fatalf("gone row = %+v, want gone with app_id kept", row)
	}
	got, _ = st.Reads().ListCandidates(ctx)
	if len(got) != 1 || got[0].ID != "port:1" {
		t.Fatalf("list after gone = %+v", got)
	}
	if c, _, adopted, _ := st.Reads().CandidatesStamp(ctx); c != 1 || adopted != 1 {
		t.Fatalf("stamp after gone = %d/_/%d, want 1/_/1", c, adopted)
	}

	// a gone row that reappears comes back alive
	if err := st.UpsertCandidates(ctx, t3+2, []CandidateRow{bravo, alpha2}); err != nil {
		t.Fatal(err)
	}
	if row, _ = st.Reads().GetCandidate(ctx, "port:2"); row.Gone || row.FirstSeen != t1 {
		t.Fatalf("revived row = %+v", row)
	}

	// unknown id
	if _, err := st.Reads().GetCandidate(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if err := st.WithTx(ctx, func(tx *Tx) error { return tx.SetCandidateApp(ctx, "nope", "x") }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetCandidateApp err = %v, want ErrNotFound", err)
	}

	// an empty scan wipes the table to gone
	if err := st.UpsertCandidates(ctx, t3+3, nil); err != nil {
		t.Fatal(err)
	}
	if c, _, _, _ := st.Reads().CandidatesStamp(ctx); c != 0 {
		t.Fatalf("count after empty scan = %d, want 0", c)
	}
}

func TestCandidateAltPortsRoundTrip(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	multi := candidateRow("docker:jellyfin:8096", 8096, "Jellyfin")
	multi.AltPorts = []int{8920, 1900}
	if err := st.UpsertCandidates(ctx, 1, []CandidateRow{multi, candidateRow("port:1", 1, "Solo")}); err != nil {
		t.Fatal(err)
	}
	if got, err := st.Reads().GetCandidate(ctx, "docker:jellyfin:8096"); err != nil || len(got.AltPorts) != 2 || got.AltPorts[0] != 8920 || got.AltPorts[1] != 1900 {
		t.Fatalf("alt_ports = %v err = %v, want [8920 1900]", got.AltPorts, err)
	}
	// A rescan replaces the list rather than appending to it.
	if err := st.UpsertCandidates(ctx, 2, []CandidateRow{multi, candidateRow("port:1", 1, "Solo")}); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Reads().GetCandidate(ctx, "docker:jellyfin:8096"); len(got.AltPorts) != 2 || got.FirstSeen != 1 {
		t.Fatalf("after rescan = %+v", got)
	}
	multi.AltPorts = nil
	if err := st.UpsertCandidates(ctx, 3, []CandidateRow{multi}); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Reads().GetCandidate(ctx, "docker:jellyfin:8096"); got.AltPorts != nil {
		t.Fatalf("alt_ports after the other ports went away = %v, want none", got.AltPorts)
	}
	// A single-port candidate stores "[]" and lists empty.
	if got, _ := st.Reads().GetCandidate(ctx, "port:1"); got.AltPorts != nil {
		t.Fatalf("solo alt_ports = %v", got.AltPorts)
	}
}

func TestCandidateAndAppAltURLsRoundTrip(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	multi := candidateRow("docker:jellyfin:8096", 8096, "Jellyfin")
	multi.AltURLs = []string{"http://192.168.1.10:8920/", "http://100.64.0.2:8920/"}
	if err := st.UpsertCandidates(ctx, 1, []CandidateRow{multi}); err != nil {
		t.Fatal(err)
	}
	gotCand, err := st.Reads().GetCandidate(ctx, "docker:jellyfin:8096")
	if err != nil {
		t.Fatal(err)
	}
	if len(gotCand.AltURLs) != 2 || gotCand.AltURLs[0] != "http://192.168.1.10:8920/" || gotCand.AltURLs[1] != "http://100.64.0.2:8920/" {
		t.Fatalf("candidate alt_urls = %v", gotCand.AltURLs)
	}

	app := App{
		ID: "jellyfin", HostID: "local", Name: "Jellyfin", Kind: "link",
		Owner: "user", Source: "discovered", Status: "active",
		AltURLs: []string{"http://100.64.0.2:8096/", "http://192.168.1.10:8920/"},
	}
	if err := st.InsertApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	gotApp, err := st.GetApp(ctx, "jellyfin")
	if err != nil {
		t.Fatal(err)
	}
	if len(gotApp.AltURLs) != 2 || gotApp.AltURLs[0] != "http://100.64.0.2:8096/" || gotApp.AltURLs[1] != "http://192.168.1.10:8920/" {
		t.Fatalf("app alt_urls = %v", gotApp.AltURLs)
	}
	if err := st.SetAppAltURLs(ctx, "jellyfin", []string{"http://100.64.0.2:8096/"}, 2); err != nil {
		t.Fatal(err)
	}
	gotApp, err = st.GetApp(ctx, "jellyfin")
	if err != nil {
		t.Fatal(err)
	}
	if len(gotApp.AltURLs) != 1 || gotApp.AltURLs[0] != "http://100.64.0.2:8096/" {
		t.Fatalf("app alt_urls after SetAppAltURLs = %v", gotApp.AltURLs)
	}
}

func TestDeleteStaleCandidates(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	const day = 24 * 60 * 60 * 1000
	now := int64(10 * day)
	rows := []CandidateRow{candidateRow("port:1", 1, "Kept"), candidateRow("port:2", 2, "Old gone"),
		candidateRow("port:3", 3, "Adopted gone"), candidateRow("port:4", 4, "Recently gone")}
	if err := st.UpsertCandidates(ctx, now-day-2, rows); err != nil {
		t.Fatal(err)
	}
	if err := st.WithTx(ctx, func(tx *Tx) error { return tx.SetCandidateApp(ctx, "port:3", "three") }); err != nil {
		t.Fatal(err)
	}
	// 2 and 3 last answered two days ago; 1 and 4 answered a second ago.
	if err := st.UpsertCandidates(ctx, now-1000, []CandidateRow{rows[0], rows[3]}); err != nil {
		t.Fatal(err)
	}
	// 4 went missing half a second ago, so it is gone but was seen recently.
	if err := st.UpsertCandidates(ctx, now-500, []CandidateRow{rows[0]}); err != nil {
		t.Fatal(err)
	}

	// Cutoff one day back: port 2 is past it, port 4 was seen a second ago,
	// port 3 is past it but adopted.
	if n, err := st.DeleteStaleCandidates(ctx, now-day); err != nil || n != 1 {
		t.Fatalf("deleted %d err = %v, want 1 (only the unadopted stale row)", n, err)
	}
	for id, want := range map[string]bool{"port:1": true, "port:2": false, "port:3": true, "port:4": true} {
		_, err := st.Reads().GetCandidate(ctx, id)
		if exists := err == nil; exists != want {
			t.Errorf("%s exists = %v, want %v (err = %v)", id, exists, want, err)
		}
	}
	// Once 24h have passed since port 4 last answered, it goes too.
	if n, err := st.DeleteStaleCandidates(ctx, now); err != nil || n != 1 {
		t.Fatalf("second delete: %d err = %v, want 1", n, err)
	}
	if _, err := st.Reads().GetCandidate(ctx, "port:3"); err != nil {
		t.Fatalf("the adopted candidate must survive every purge: %v", err)
	}
}
