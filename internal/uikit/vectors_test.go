package uikit

import (
	"embed"
	"encoding/json"
	"io/fs"
	"testing"
)

// The vectors are embedded so the compiled test binary runs on a machine that
// has no source tree (batch plan D6). See testdata/README.md for how they are
// produced.
//
//go:embed testdata/tokens.json testdata/pack/*.json
var vectorFS embed.FS

func readVector(t *testing.T, path string, v any) {
	t.Helper()
	b, err := fs.ReadFile(vectorFS, path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
}
