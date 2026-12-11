package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
)

// seededDir returns a data directory holding apps a and b.
func seededDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ctx := context.Background()
	st, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"a", "b"} {
		err := st.InsertApp(ctx, store.App{
			ID: id, HostID: "local", Name: strings.ToUpper(id) + "pp", Kind: "app", Owner: "tester", Source: "cli", Status: "active",
			LocalURL: "http://127.0.0.1:8000", NotifyKey: "SECRETKEYVALUE-" + id, CreatedAt: int64(i + 1), UpdatedAt: int64(i + 1),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func errCodeOf(err error) string {
	var he *herr.Error
	if errors.As(err, &he) {
		return he.Code
	}
	return ""
}

func TestUISpecJSON(t *testing.T) {
	out, err := run(t, "ui", "spec", "--json", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal([]byte(out), &spec); err != nil || spec.Version == "" {
		t.Fatalf("output = %q (err %v)", out, err)
	}
}

func TestLayoutGetAndOps(t *testing.T) {
	dir := seededDir(t)
	out, err := run(t, "layout", "get", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var l struct {
		ID    string            `json:"id"`
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &l); err != nil || l.ID != "desktop-horizontal" || len(l.Items) != 2 {
		t.Fatalf("output = %q (err %v)", out, err)
	}

	out, err = run(t, "layout", "get", "--data-dir", dir)
	if err != nil || !strings.Contains(out, "app:a") || !strings.Contains(out, "app:b") {
		t.Fatalf("text output = %q (err %v)", out, err)
	}

	out, err = run(t, "layout", "place", "b", "--size", "m", "--index", "0", "--agent", "claude-code", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var wr struct {
		Status   string `json:"status"`
		ChangeID string `json:"change_id"`
		Result   struct {
			Items []struct {
				Key  string `json:"key"`
				Size string `json:"size"`
			} `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &wr); err != nil || wr.Status != "applied" || wr.ChangeID == "" ||
		wr.Result.Items[0].Key != "app:b" || wr.Result.Items[0].Size != "m" {
		t.Fatalf("place = %q (err %v)", out, err)
	}

	// dry run reports but leaves the stored layout alone
	out, err = run(t, "layout", "remove", "a", "--dry-run", "--json", "--data-dir", dir)
	if err != nil || !strings.Contains(out, `"dry_run"`) {
		t.Fatalf("dry run = %q (err %v)", out, err)
	}
	out, _ = run(t, "change", "list", "--json", "--data-dir", dir)
	var cl struct {
		Changes []struct {
			Actor string `json:"actor"`
		} `json:"changes"`
	}
	if err := json.Unmarshal([]byte(out), &cl); err != nil || len(cl.Changes) != 1 || cl.Changes[0].Actor != "agent:claude-code" {
		t.Fatalf("changes = %q (err %v)", out, err)
	}

	// bad input surfaces a herr error
	_, err = run(t, "layout", "place", "a", "--size", "huge", "--data-dir", dir)
	if errCodeOf(err) != "invalid_size" {
		t.Fatalf("err = %v", err)
	}
	_, err = run(t, "layout", "place", "a", "--at", "oops", "--data-dir", dir)
	if errCodeOf(err) != "invalid_position" {
		t.Fatalf("err = %v", err)
	}
	_, err = run(t, "layout", "place", "a", "--agent", "Bad Name", "--data-dir", dir)
	if errCodeOf(err) != "invalid_actor" {
		t.Fatalf("err = %v", err)
	}
}

func TestThemeSetGetAndRevert(t *testing.T) {
	dir := seededDir(t)
	out, err := run(t, "theme", "set", "--radius", "20", "--card", "outline", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var wr struct {
		ChangeID string `json:"change_id"`
		Result   struct {
			Params struct {
				Radius int    `json:"radius"`
				Card   string `json:"card"`
				Gap    int    `json:"gap"`
			} `json:"params"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &wr); err != nil || wr.Result.Params.Radius != 20 || wr.Result.Params.Card != "outline" || wr.Result.Params.Gap != 12 {
		t.Fatalf("set = %q (err %v)", out, err)
	}

	out, err = run(t, "theme", "get", "--data-dir", dir)
	if err != nil || !strings.Contains(out, "radius=20") {
		t.Fatalf("get = %q (err %v)", out, err)
	}

	// agents cannot change icons / flow; the user's CLI can
	_, err = run(t, "theme", "set", "--icons", "mono", "--agent", "bot", "--data-dir", dir)
	if errCodeOf(err) != "param_not_agent_writable" {
		t.Fatalf("err = %v", err)
	}
	if _, err = run(t, "theme", "set", "--icons", "mono", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	_, err = run(t, "theme", "set", "--radius", "99", "--data-dir", dir)
	if errCodeOf(err) != "theme_out_of_range" {
		t.Fatalf("err = %v", err)
	}
	_, err = run(t, "theme", "set", "--data-dir", dir)
	if errCodeOf(err) != "empty_patch" {
		t.Fatalf("err = %v", err)
	}

	// the first change has a later one on the same target
	_, err = run(t, "change", "revert", wr.ChangeID, "--data-dir", dir)
	if errCodeOf(err) != "revert_conflict" {
		t.Fatalf("err = %v", err)
	}
	if _, err = run(t, "change", "revert", wr.ChangeID, "--cascade", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	out, _ = run(t, "theme", "get", "--data-dir", dir)
	if !strings.Contains(out, "radius=12") || !strings.Contains(out, "icons=color") {
		t.Fatalf("not restored: %q", out)
	}
}

func TestAppContextAndAppearance(t *testing.T) {
	dir := seededDir(t)
	out, err := run(t, "app", "context", "a", "--prompt", "--data-dir", dir)
	if err != nil || !strings.Contains(out, "HT1-A0-") || !strings.Contains(out, "~/.local/share/hearth/docs/agent.md") || strings.Contains(out, "SECRETKEY") {
		t.Fatalf("prompt = %q (err %v)", out, err)
	}
	out, err = run(t, "app", "context", "a", "--json", "--data-dir", dir)
	if err != nil || !json.Valid([]byte(out)) || strings.Contains(out, "SECRETKEY") {
		t.Fatalf("json = %q (err %v)", out, err)
	}
	_, err = run(t, "app", "context", "zzz", "--data-dir", dir)
	if errCodeOf(err) != "app_not_found" {
		t.Fatalf("err = %v", err)
	}

	out, err = run(t, "app", "appearance", "a", "--name", "Alpha2", "--glyph", "Q", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var wr struct {
		ChangeID string `json:"change_id"`
		Result   struct {
			Name string `json:"name"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &wr); err != nil || wr.Result.Name != "Alpha2" || wr.ChangeID == "" {
		t.Fatalf("appearance = %q (err %v)", out, err)
	}
	_, err = run(t, "app", "appearance", "a", "--data-dir", dir)
	if errCodeOf(err) != "empty_patch" {
		t.Fatalf("err = %v", err)
	}
}

func TestPaletteUpsertFromFileAndRemove(t *testing.T) {
	dir := seededDir(t)
	file := filepath.Join(t.TempDir(), "p.json")
	pal := `{"id":"haiyan","name":"海盐","kind":"scheme","neutral":{"hue":200,"chroma":0.005},"accent":{"hue":200,"chroma":0.07,"light_l":0.47,"dark_l":0.82}}`
	if err := os.WriteFile(file, []byte(pal), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "palette", "upsert", "-f", file, "--json", "--data-dir", dir)
	if err != nil || !strings.Contains(out, `"applied"`) {
		t.Fatalf("upsert = %q (err %v)", out, err)
	}
	// stdin works too, and the id of a built-in is refused
	_, err = runIn(t, strings.Replace(pal, `"haiyan"`, `"ink"`, 1), "palette", "upsert", "-f", "-", "--data-dir", dir)
	if errCodeOf(err) != "palette_builtin" {
		t.Fatalf("err = %v", err)
	}
	if _, err = run(t, "palette", "upsert", "-f", filepath.Join(t.TempDir(), "missing.json"), "--data-dir", dir); errCodeOf(err) != "invalid_argument" {
		t.Fatalf("err = %v", err)
	}
	out, err = run(t, "palette", "remove", "haiyan", "--json", "--data-dir", dir)
	if err != nil || !strings.Contains(out, `"applied"`) {
		t.Fatalf("remove = %q (err %v)", out, err)
	}
	_, err = run(t, "palette", "remove", "haiyan", "--data-dir", dir)
	if errCodeOf(err) != "palette_not_found" {
		t.Fatalf("err = %v", err)
	}
}

func TestChangeListEmpty(t *testing.T) {
	out, err := run(t, "change", "list", "--data-dir", t.TempDir())
	if err != nil || !strings.Contains(out, "no changes") {
		t.Fatalf("out = %q (err %v)", out, err)
	}
	out, err = run(t, "change", "list", "--json", "--data-dir", t.TempDir())
	if err != nil || !strings.Contains(out, `"changes": []`) {
		t.Fatalf("json = %q (err %v)", out, err)
	}
}

func TestAgentDocsHasDecoratingSection(t *testing.T) {
	out, err := run(t, "agent-docs", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"主屏布局、外观与工具总览（Hearth）", "hearth ui spec", "change_id", "fix_hint"} {
		if !strings.Contains(out, want) {
			t.Errorf("agent-docs lacks %q", want)
		}
	}
}
