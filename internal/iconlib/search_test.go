package iconlib

import (
	"sort"
	"testing"
	"testing/fstest"
)

// TestSearch runs against the embedded library (M4 批次计划 S4 用例表).
func TestSearch(t *testing.T) {
	if _, _, ok := Icon("immich"); !ok {
		t.Fatal("embedded library lacks immich; run scripts/iconlib-update.sh")
	}
	got := Search("imm", 24)
	found := false
	for _, s := range got {
		if s == "immich" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Search(\"imm\", 24) = %v, want immich among them", got)
	}

	all := Search("", 3)
	if len(all) != 3 {
		t.Fatalf("Search(\"\", 3) = %v, want 3 slugs", all)
	}
	if !sort.StringsAreSorted(all) {
		t.Fatalf("Search(\"\", 3) = %v, want ascending", all)
	}

	if got := Search("zzz", 24); len(got) != 0 {
		t.Fatalf("Search(\"zzz\", 24) = %v, want none", got)
	}
}

// TestSearchLib covers the method on a deterministic fixture library.
func TestSearchLib(t *testing.T) {
	l, err := testFS(sampleList, sampleIndex, map[string]string{
		"jellyfin.svg":       "<svg/>",
		"home-assistant.svg": "<svg/>",
		"adguard-home.svg":   "<svg/>",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Search("", 2); len(got) != 2 || got[0] != "adguard-home" || got[1] != "home-assistant" {
		t.Fatalf("Search(\"\", 2) = %v", got)
	}
	if got := l.Search("guard", 5); len(got) != 1 || got[0] != "adguard-home" {
		t.Fatalf("Search(\"guard\", 5) = %v", got)
	}
	if got := l.Search("GUARD", 5); len(got) != 1 { // q is normalized
		t.Fatalf("Search(\"GUARD\", 5) = %v", got)
	}
	if got := l.Search("nothing", 5); len(got) != 0 {
		t.Fatalf("Search(\"nothing\", 5) = %v", got)
	}
	if got := l.Search("", 0); got != nil {
		t.Fatalf("Search(\"\", 0) = %v, want nil", got)
	}
}

// TestSearchEmptyLib: the placeholder state (no download yet) searches to
// nothing without panicking.
func TestSearchEmptyLib(t *testing.T) {
	meta := fstest.MapFS{"list.txt": &fstest.MapFile{Data: []byte("jellyfin\n")}, "index.json": &fstest.MapFile{Data: []byte(`{"version":1,"icons":{}}`)}}
	l, err := New(meta, fstest.MapFS{})
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Search("", 24); len(got) != 0 {
		t.Fatalf("Search on empty library = %v", got)
	}
}
