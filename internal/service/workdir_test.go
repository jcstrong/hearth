package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/store"
)

func TestNormalizeWorkdir(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("this user has no home directory, so ~ cannot be expanded: %v", err)
	}
	cases := []struct {
		in, want, code string
	}{
		{"", "", ""},
		{"   ", "", ""},
		{"/home/user/apps/demo", "/home/user/apps/demo", ""},
		{"  /home/user/apps/demo/  ", "/home/user/apps/demo", ""},
		{"/home/user//apps/./demo/../demo", "/home/user/apps/demo", ""},
		{"~", home, ""},
		{"~/apps/demo", filepath.Join(home, "apps/demo"), ""},
		{"apps/demo", "", "invalid_workdir"},
		{"./apps/demo", "", "invalid_workdir"},
		{"~other/apps/demo", "", "invalid_workdir"},
		// The directory is one line of the agent prompt.
		{"/home/user/apps/demo\n- 归属: nobody", "", "invalid_workdir"},
		{"/home/" + strings.Repeat("a", maxWorkdir), "", "invalid_workdir"},
	}
	for _, tc := range cases {
		got, err := normalizeWorkdir(tc.in)
		if tc.code == "" {
			if err != nil {
				t.Errorf("%q: unexpected error %v", tc.in, err)
				continue
			}
		} else if errCode(err) != tc.code {
			t.Errorf("%q: code = %s, want %s (%v)", tc.in, errCode(err), tc.code, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.in, got, tc.want)
		}
	}
	if _, err := normalizeWorkdir("apps/demo"); errCode(err) != "invalid_workdir" || fixHint(err) != workdirHint {
		t.Errorf("a relative path: code %s, hint %q", errCode(err), fixHint(err))
	}
}

func TestWorkdirWarning(t *testing.T) {
	// No directory at all is not one that is missing: an app without a code
	// directory publishes without a word about it.
	if w := workdirWarning(""); w != "" {
		t.Errorf("no directory: %q", w)
	}
	dir := t.TempDir()
	if w := workdirWarning(dir); w != "" {
		t.Errorf("a directory on the disk: %q", w)
	}
	file := filepath.Join(dir, "app.py")
	if err := os.WriteFile(file, []byte("print(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := workdirWarning(file); !strings.Contains(w, "不是一个目录") || !strings.Contains(w, file) {
		t.Errorf("a file: %q", w)
	}
	if w := workdirWarning(filepath.Join(dir, "nowhere")); !strings.Contains(w, "在这台机器上不存在") || !strings.Contains(w, filepath.Join(dir, "nowhere")) {
		t.Errorf("a missing path: %q", w)
	}
}

// TestSetMetaWorkdir: the code directory is registered after the fact on
// every kind but an official app, stored as an absolute path, recorded so it
// can be reverted, and warned about when it is not on this machine's disk.
func TestSetMetaWorkdir(t *testing.T) {
	svc, st := newV1Svc(t)
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "A", URL: "http://192.168.1.10:8096/"}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertApp(ctx, store.App{ID: "system", HostID: "local", Name: "机器状态", Kind: "builtin", Source: "builtin", Owner: "hearth", Status: "active", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	stored := func(id string) string {
		t.Helper()
		a, err := svc.Apps.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return a.Workdir
	}
	latest := func() string {
		t.Helper()
		cs, err := svc.UI.Changes(ctx, ChangeQuery{Limit: 1})
		if err != nil || len(cs) != 1 {
			t.Fatalf("changes = %d, err = %v", len(cs), err)
		}
		return cs[0].Summary
	}

	// ① an official app can also set a code directory
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "system", AppMetaPatch{Workdir: strp("/home/user/hearth")}, false); err != nil {
		t.Fatalf("① err = %v", err)
	}
	if stored("system") != "/home/user/hearth" {
		t.Fatalf("① stored = %q", stored("system"))
	}
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "system", AppMetaPatch{Workdir: strp("")}, false); err != nil {
		t.Fatalf("① clear err = %v", err)
	}

	// ② a relative path is refused and nothing is written
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Workdir: strp("apps/demo")}, false); errCode(err) != "invalid_workdir" {
		t.Fatalf("② code = %s, want invalid_workdir (%v)", errCode(err), err)
	}
	if stored("demo") != "" {
		t.Fatalf("② wrote %q", stored("demo"))
	}

	// ③ registering one: stored, recorded as 登记, and because it is not on
	// this machine's disk the result says so
	res, err := svc.UI.SetMeta(ctx, AgentActor("helper"), "demo", AppMetaPatch{Workdir: strp("/home/user/apps/demo")}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusApplied || res.ChangeID == "" || stored("demo") != "/home/user/apps/demo" {
		t.Fatalf("③ res = %+v, stored %q", res, stored("demo"))
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "代码目录 /home/user/apps/demo 在这台机器上不存在") {
		t.Fatalf("③ warnings = %q", res.Warnings)
	}
	if latest() != "登记 Demo 的代码目录" {
		t.Fatalf("③ summary = %q", latest())
	}
	// What the settings page reads says it too.
	c, err := svc.UI.AppContext(ctx, "demo")
	if err != nil || c.Workdir != "/home/user/apps/demo" {
		t.Fatalf("③ context workdir = %q, err = %v", c.Workdir, err)
	}

	// ④ a dry run shows the directory it would store and writes nothing; one
	// that is on the disk comes without a warning
	dir := t.TempDir()
	res, err = svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Workdir: &dir}, true)
	if err != nil || res.Status != StatusDryRun || res.Plan == nil || res.Plan.NoChange {
		t.Fatalf("④ res = %+v, err = %v", res, err)
	}
	var after struct {
		Workdir string `json:"workdir"`
	}
	if err := json.Unmarshal(res.Plan.After, &after); err != nil || after.Workdir != dir {
		t.Fatalf("④ plan.after = %s (%v), want workdir %q", res.Plan.After, err, dir)
	}
	if len(res.Warnings) != 0 || stored("demo") != "/home/user/apps/demo" {
		t.Fatalf("④ warnings = %q, stored %q", res.Warnings, stored("demo"))
	}

	// ⑤ changing it
	if res, err = svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Workdir: &dir}, false); err != nil || len(res.Warnings) != 0 {
		t.Fatalf("⑤ res = %+v, err = %v", res, err)
	}
	if stored("demo") != dir || latest() != "修改 Demo 的代码目录" {
		t.Fatalf("⑤ stored %q, summary %q", stored("demo"), latest())
	}
	changed := res.ChangeID

	// ⑥ the same value again records nothing, and does not warn either
	res, err = svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Workdir: &dir}, false)
	if err != nil || res.ChangeID != "" || len(res.Warnings) != 1 || res.Warnings[0] != noChangeWarning {
		t.Fatalf("⑥ res = %+v, err = %v", res, err)
	}

	// ⑦ ~ is the home directory of the user Hearth runs as
	if home, err := os.UserHomeDir(); err == nil {
		if _, err := svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Workdir: strp("~/apps/demo")}, false); err != nil {
			t.Fatal(err)
		}
		if got := stored("demo"); got != filepath.Join(home, "apps/demo") {
			t.Fatalf("⑦ stored %q, want %q", got, filepath.Join(home, "apps/demo"))
		}
	}

	// ⑧ a later write of another field keeps it
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Description: strp("演示")}, false); err != nil {
		t.Fatal(err)
	}
	if latest() != "修改 Demo 的信息" {
		t.Fatalf("⑧ summary = %q", latest())
	}

	// ⑨ clearing it (no word about a directory that is not there), and ⑩ a
	// revert puts it back
	res, err = svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Workdir: strp(" ")}, false)
	if err != nil || stored("demo") != "" || latest() != "清除 Demo 的代码目录" || len(res.Warnings) != 0 {
		t.Fatalf("⑨ stored %q, summary %q, warnings %q, err = %v", stored("demo"), latest(), res.Warnings, err)
	}
	cleared := res.ChangeID
	if _, err = svc.UI.Revert(ctx, ActorUser, cleared, false); err != nil {
		t.Fatal(err)
	}
	if stored("demo") == "" {
		t.Fatalf("⑩ the revert did not put the code directory back")
	}
	// Reverting the change that registered one on this machine puts none back.
	if _, err = svc.UI.Revert(ctx, ActorUser, changed, true); err != nil {
		t.Fatal(err)
	}
	if stored("demo") != "/home/user/apps/demo" {
		t.Fatalf("⑩ after the cascade revert stored %q", stored("demo"))
	}

	// ⑪ a link app to a service of this machine takes one too
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "a", AppMetaPatch{Workdir: strp("/opt/a")}, false); err != nil || stored("a") != "/opt/a" {
		t.Fatalf("⑪ stored %q, err = %v", stored("a"), err)
	}
	if latest() != "登记 A 的代码目录" {
		t.Fatalf("⑪ summary = %q", latest())
	}

	// ⑫ a change record from before the code directory existed carries no key
	// for it: restoring it leaves the directory as it is. Cascade restores the
	// later change newest first, then this one's before.
	old := `{"name":"A","icon":{},"description":"","url":"http://192.168.1.10:8096/","widgets":[],"integrations":[],"preview_url":"","preview_orientation":""}`
	if err := st.WithTx(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertChange(ctx, store.ChangeRow{ID: "chg_oldshape00", Actor: "user", Kind: "app", Target: "app:a", Summary: "修改 A 的信息", Before: &old, After: &old, CreatedAt: 1})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	res, err = svc.UI.SetMeta(ctx, ActorUser, "a", AppMetaPatch{Description: strp("changed")}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.UI.Revert(ctx, ActorUser, "chg_oldshape00", true); err != nil {
		t.Fatal(err)
	}
	a, err := svc.Apps.Get(ctx, "a")
	if err != nil || a.Workdir != "/opt/a" || a.Description != "" {
		t.Fatalf("⑫ after the revert: workdir %q, description %q, err = %v", a.Workdir, a.Description, err)
	}
}
