package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

// TestMCPSetMetaWorkdir: app_set_meta registers an app's code directory
// after the fact — the tool takes it, its schema and description say what
// each kind fills — and app_context, the tool an agent reads an app back
// with, answers with it.
func TestMCPSetMetaWorkdir(t *testing.T) {
	cs, st := connectV1(t)
	ctx := context.Background()
	for _, a := range []store.App{
		{ID: "jjz", HostID: "local", Name: "进京证管家", Kind: "service", Source: "mcp", Owner: "openclaw", Status: "active", CreatedAt: 1, UpdatedAt: 1},
		{ID: "system", HostID: "local", Name: "机器状态", Kind: "builtin", Source: "builtin", Owner: "hearth", Status: "active", CreatedAt: 1, UpdatedAt: 1},
	} {
		if err := st.InsertApp(ctx, a); err != nil {
			t.Fatal(err)
		}
	}

	// The schema takes workdir, and the description says what each kind fills.
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var described bool
	for _, tl := range tools.Tools {
		if tl.Name != "app_set_meta" {
			continue
		}
		raw, err := json.Marshal(tl.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil || schema.Properties["workdir"] == nil {
			t.Errorf("app_set_meta schema has no workdir: %s (%v)", raw, err)
		}
		described = strings.Contains(tl.Description, "workdir") && strings.Contains(tl.Description, "static") &&
			strings.Contains(tl.Description, "never a path inside the container")
	}
	if !described {
		t.Error("app_set_meta does not say what each kind's workdir is")
	}

	// Registering one: recorded, and warned about because it is not on this disk.
	dir := filepath.Join(t.TempDir(), "gone")
	var out service.WriteResult[service.HomeApp]
	structured(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "jjz", "workdir": dir}), &out)
	if out.Status != service.StatusApplied || out.ChangeID == "" {
		t.Fatalf("app_set_meta: %s %q", out.Status, out.ChangeID)
	}
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], dir) {
		t.Fatalf("warnings = %q", out.Warnings)
	}
	readContext := func() service.AppContext {
		t.Helper()
		var c service.AppContext
		structured(t, call(t, cs, "app_context", map[string]any{"app_id": "jjz"}), &c)
		return c
	}
	if c := readContext(); c.Workdir != dir || !strings.Contains(c.Prompt, "- 代码目录: "+dir+"\n") {
		t.Errorf("app_context: workdir %q\n%s", c.Workdir, c.Prompt)
	}

	// A dry run plans it and writes nothing.
	structured(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "jjz", "workdir": "/opt/jjz", "dry_run": true}), &out)
	if out.Status != service.StatusDryRun || out.Plan == nil || !strings.Contains(string(out.Plan.After), `"workdir":"/opt/jjz"`) {
		t.Fatalf("dry run: %s %+v", out.Status, out.Plan)
	}
	if a, err := st.GetApp(ctx, "jjz"); err != nil || a.Workdir != dir {
		t.Fatalf("the dry run wrote %q, want %q (%v)", a.Workdir, dir, err)
	}

	// An official app has none, and a relative path is not a directory on
	// this machine.
	wantToolErr(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "system", "workdir": "/opt/hearth"}), "app_kind_mismatch")
	wantToolErr(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "jjz", "workdir": "apps/jjz"}), "invalid_workdir")

	// ~ is the home directory of the user Hearth runs as.
	if home, err := os.UserHomeDir(); err == nil {
		structured(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "jjz", "workdir": "~/apps/jjz"}), &out)
		if a, err := st.GetApp(ctx, "jjz"); err != nil || a.Workdir != filepath.Join(home, "apps/jjz") {
			t.Fatalf("stored %q, want %q (%v)", a.Workdir, filepath.Join(home, "apps/jjz"), err)
		}
	}

	// "" clears it.
	structured(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "jjz", "workdir": ""}), &out)
	if out.ChangeID == "" {
		t.Fatalf("clearing: %s %q", out.Status, out.ChangeID)
	}
	if c := readContext(); c.Workdir != "" || !strings.Contains(c.Prompt, "- 代码目录: 未登记\n") {
		t.Errorf("after clearing: workdir %q\n%s", c.Workdir, c.Prompt)
	}
}
