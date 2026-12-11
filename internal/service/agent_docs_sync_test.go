package service

import (
	"os"
	"testing"

	"github.com/jcstrong/hearth/site"
)

func TestSyncLocalDocs(t *testing.T) {
	dir := t.TempDir()
	path, err := SyncLocalDocs(dir)
	if err != nil {
		t.Fatalf("SyncLocalDocs: %v", err)
	}
	wantPath := LocalAgentDocPath(dir)
	if path != wantPath {
		t.Fatalf("path = %q, want %q", path, wantPath)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != site.AgentDocMD || len(got) == 0 {
		t.Fatalf("synced content mismatch (len %d vs %d)", len(got), len(site.AgentDocMD))
	}

	// Idempotent second call when unchanged.
	if path2, err := SyncLocalDocs(dir); err != nil || path2 != path {
		t.Fatalf("second SyncLocalDocs = %q, %v", path2, err)
	}

	// Overwrites stale content.
	if err := os.WriteFile(path, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SyncLocalDocs(dir); err != nil {
		t.Fatalf("SyncLocalDocs overwrite: %v", err)
	}
	got2, err := os.ReadFile(path)
	if err != nil || string(got2) != site.AgentDocMD {
		t.Fatalf("stale content was not refreshed: %q, %v", got2, err)
	}
}
