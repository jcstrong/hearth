package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

// TestCLIPublishWorkdir: `app publish --workdir` takes a relative path from
// the current directory, as --static does, and a directory that is not on
// this disk is a note.
func TestCLIPublishWorkdir(t *testing.T) {
	dir := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	publish := func(more ...string) (string, error) {
		t.Helper()
		return run(t, append([]string{"app", "publish", "--name", "Daily", "--id", "daily", "--static", staticSite(t), "--no-expose", "--data-dir", dir}, more...)...)
	}
	if out, err := publish("--workdir", "."); err != nil || !strings.HasPrefix(out, "published daily (Daily)\n") {
		t.Fatalf("publish --workdir .: %v\n%s", err, out)
	}
	out, err := run(t, "app", "context", "daily", "--json", "--data-dir", dir)
	var c service.AppContext
	if err != nil || json.Unmarshal([]byte(out), &c) != nil || c.Workdir != cwd {
		t.Fatalf("context: workdir %q, want the current directory %q (%v)\n%s", c.Workdir, cwd, err, out)
	}

	// Published again with another relative one, on a dry run: resolved the
	// same way, and the missing directory is a note. Nothing is written.
	sub := filepath.Join(cwd, "sub")
	if out, err = publish("--workdir", "./sub", "--dry-run", "--json"); err != nil {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	var res struct {
		App   service.App `json:"app"`
		Notes []string    `json:"notes"`
		Dry   bool        `json:"dry_run"`
	}
	if json.Unmarshal([]byte(out), &res) != nil || !res.Dry || res.App.Workdir != sub ||
		!slices.Contains(res.Notes, "代码目录 "+sub+" 在这台机器上不存在，请核对路径") {
		t.Fatalf("dry run --json: %s", out)
	}
	if out, err = run(t, "app", "context", "daily", "--json", "--data-dir", dir); err != nil || json.Unmarshal([]byte(out), &c) != nil || c.Workdir != cwd {
		t.Fatalf("the dry run stored %q (%v)", c.Workdir, err)
	}
}
