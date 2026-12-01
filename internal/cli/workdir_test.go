package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

// TestCLIAppMetaWorkdir: `hearth app meta --workdir` registers the code
// directory after the fact; a relative path is taken from the current
// directory, the dry-run line names the change, and the app's context shows
// the directory.
func TestCLIAppMetaWorkdir(t *testing.T) {
	dir := t.TempDir()
	if _, err := run(t, "app", "add", "--name", "Demo", "--url", "http://192.168.1.10:5199/", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone")
	// stored is the code directory app_context answers with.
	stored := func() string {
		t.Helper()
		out, err := run(t, "app", "context", "demo", "--json", "--data-dir", dir)
		if err != nil {
			t.Fatal(err)
		}
		var c service.AppContext
		if err := json.Unmarshal([]byte(out), &c); err != nil {
			t.Fatalf("context = %s (%v)", out, err)
		}
		return c.Workdir
	}

	// Registering one: applied, and the warning names the directory that is
	// not on this disk.
	out, err := run(t, "app", "meta", "demo", "--workdir", gone, "--data-dir", dir)
	if err != nil || !strings.HasPrefix(out, "applied chg_") || !strings.Contains(out, "warning: 代码目录 "+gone+" 在这台机器上不存在") {
		t.Fatalf("meta --workdir: %v\n%s", err, out)
	}
	if stored() != gone {
		t.Fatalf("stored %q, want %q", stored(), gone)
	}
	if out, err = run(t, "app", "context", "demo", "--prompt", "--data-dir", dir); err != nil || !strings.Contains(out, "- 代码目录: "+gone+"\n") {
		t.Fatalf("context --prompt: %v\n%s", err, out)
	}

	// The dry-run line is the change the service would record, --json carries
	// the plan, and nothing is written.
	other := filepath.Join(dir, "other")
	if out, err = run(t, "app", "meta", "demo", "--workdir", other, "--dry-run", "--data-dir", dir); err != nil || !strings.HasPrefix(out, "dry run: 修改 Demo 的代码目录\n") {
		t.Fatalf("dry run: %v\n%q", err, out)
	}
	if out, err = run(t, "app", "meta", "demo", "--workdir", other, "--dry-run", "--json", "--data-dir", dir); err != nil {
		t.Fatalf("dry run --json: %v\n%s", err, out)
	}
	var plan service.WriteResult[service.HomeApp]
	var after struct {
		Workdir string `json:"workdir"`
	}
	if json.Unmarshal([]byte(out), &plan) != nil || plan.Status != service.StatusDryRun || plan.Plan == nil ||
		json.Unmarshal(plan.Plan.After, &after) != nil || after.Workdir != other || plan.Plan.Summary != "修改 Demo 的代码目录" {
		t.Fatalf("dry run --json: %s", out)
	}
	if stored() != gone {
		t.Fatalf("the dry run stored %q", stored())
	}

	// A relative path is taken from the current directory, and a directory
	// that is on the disk comes without a warning.
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if out, err = run(t, "app", "meta", "demo", "--workdir", ".", "--data-dir", dir); err != nil || !strings.HasPrefix(out, "applied chg_") || strings.Contains(out, "warning:") {
		t.Fatalf("meta --workdir .: %v\n%s", err, out)
	}
	if stored() != cwd {
		t.Fatalf("stored %q, want the current directory %q", stored(), cwd)
	}

	// Clearing it, and the dry-run line of registering one on an app that has none.
	if out, err = run(t, "app", "meta", "demo", "--workdir", "", "--data-dir", dir); err != nil || !strings.HasPrefix(out, "applied chg_") || stored() != "" {
		t.Fatalf("clearing: %v\n%s", err, out)
	}
	if out, err = run(t, "app", "meta", "demo", "--workdir", gone, "--dry-run", "--data-dir", dir); err != nil || !strings.HasPrefix(out, "dry run: 登记 Demo 的代码目录\n") {
		t.Fatalf("dry run of registering: %v\n%q", err, out)
	}
}
