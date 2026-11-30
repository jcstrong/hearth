package barkscan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	fullKey1 = "AbCdEfGhIjKlMnOpQrSt12"
	fullKey2 = "ZyXwVuTsRqPoNmLkJiHg98"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanFindsAndRedacts(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "a.sh"), "#!/bin/sh\ncurl -s https://api.day.app/"+fullKey1+"/title/body?level=passive\n")
	write(t, filepath.Join(root, "sub/b.py"), "import os\nBARK_KEY = '"+fullKey2+"'\nrequests.post(u, json={\"device_key\": k})\n")
	write(t, filepath.Join(root, "c.sh"), "export BARK_KEY=$MY_KEY\nBARK_URL=https://click.example/ is not a key\n")
	write(t, filepath.Join(root, "node_modules/x/d.js"), "api.day.app/"+fullKey1+"\n")
	write(t, filepath.Join(root, ".git/config"), "api.day.app/"+fullKey1+"\n")
	write(t, filepath.Join(root, "bin.dat"), "api.day.app/"+fullKey1+"\x00\x01\x02")
	write(t, filepath.Join(root, "big.txt"), strings.Repeat("x", maxFileBytes+10)+"api.day.app/"+fullKey1)
	if err := os.Symlink(filepath.Join(root, "a.sh"), filepath.Join(root, "link.sh")); err != nil {
		t.Fatal(err)
	}

	refs, st, err := Scan([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	type k struct {
		file string
		line int
		kind string
	}
	got := map[k]Ref{}
	for _, r := range refs {
		got[k{filepath.Base(r.File), r.Line, r.Kind}] = r
	}
	want := []k{{"a.sh", 2, "api-url"}, {"b.py", 2, "key-var"}, {"b.py", 3, "push-api"}, {"c.sh", 1, "key-var"}}
	for _, w := range want {
		if _, ok := got[w]; !ok {
			t.Errorf("missing %+v; got %+v", w, got)
		}
	}
	if len(refs) != len(want) {
		t.Errorf("got %d refs, want %d: %+v", len(refs), len(want), refs)
	}
	for _, r := range refs {
		if strings.Contains(r.Snippet, fullKey1) || strings.Contains(r.Snippet, fullKey2) {
			t.Errorf("snippet leaks a full key: %q", r.Snippet)
		}
		if len(r.KeyHint) > 4 {
			t.Errorf("key hint longer than 4 chars: %q", r.KeyHint)
		}
	}
	if r := got[k{"a.sh", 2, "api-url"}]; r.KeyHint != "AbCd" || !strings.Contains(r.Snippet, "api.day.app/AbCd***") {
		t.Errorf("api-url ref = %+v", r)
	}
	if r := got[k{"c.sh", 1, "key-var"}]; r.KeyHint != "" {
		t.Errorf("a variable reference has no literal key, hint = %q", r.KeyHint)
	}
	if st.FilesScanned < 3 || st.FilesSkipped < 3 {
		t.Errorf("stats = %+v (want >=3 scanned; binary, big file and symlink skipped)", st)
	}
}

func TestScanSingleFileAndMissingRoot(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "one.sh")
	write(t, f, "curl api.day.app/"+fullKey1+"\n")
	refs, _, err := Scan([]string{f})
	if err != nil || len(refs) != 1 {
		t.Fatalf("refs=%v err=%v", refs, err)
	}
	if _, _, err := Scan([]string{filepath.Join(dir, "nope")}); err == nil {
		t.Fatal("a missing root must be an error")
	}
}

func TestPushAPILineWithEmbeddedURLIsRedacted(t *testing.T) {
	r, ok := match(`{"device_key": "x", "url": "https://api.day.app/` + fullKey1 + `"}`)
	if !ok {
		t.Fatal("no match")
	}
	if strings.Contains(r.Snippet, fullKey1) {
		t.Fatalf("leak: %q", r.Snippet)
	}
}
