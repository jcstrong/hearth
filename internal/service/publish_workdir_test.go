package service

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestPublishWorkdir: a publish stores the code directory the way app_set_meta
// does — an absolute path, ~ expanded, a relative one refused — and its notes
// say when it is not on this machine's disk.
func TestPublishWorkdir(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("this user has no home directory, so ~ cannot be expanded: %v", err)
	}
	missing := func(name string) (given, want string) {
		t.Helper()
		return "~/" + name, filepath.Join(home, name)
	}
	missingWarning := func(dir string) string {
		return "代码目录 " + dir + " 在这台机器上不存在，请核对路径"
	}

	// a service app
	svc, _ := newV1Svc(t)
	if _, err := svc.Apps.Publish(context.Background(), PublishRequest{Name: "Demo", ID: "demo", Port: 5199, Workdir: "apps/demo"}); errCode(err) != "invalid_workdir" {
		t.Fatalf("a relative code directory: %s (%v)", errCode(err), err)
	}
	given, want := missing("hearth-test-" + randSuffix(8))
	res, err := svc.Apps.Publish(context.Background(), PublishRequest{Name: "Demo", ID: "demo", Port: 5199, Workdir: given})
	if err != nil || res.App.Workdir != want || !slices.Contains(res.Notes, missingWarning(want)) {
		t.Fatalf("publish: %+v notes %q, err = %v", res.App, res.Notes, err)
	}
	if a, err := svc.Apps.Get(context.Background(), "demo"); err != nil || a.Workdir != want {
		t.Fatalf("stored %q, want %q (%v)", a.Workdir, want, err)
	}

	// a static app: the same on a dry run, which writes nothing
	ssvc, _, _, _ := newStaticSvc(t, fakeProber{}, [2]int{})
	site := siteDir(t, map[string]string{"index.html": "x"})
	given, want = missing("hearth-test-" + randSuffix(8))
	res, err = ssvc.Apps.Publish(bg, PublishRequest{Name: "daily", StaticPath: site, NoExpose: true, Workdir: given, DryRun: true})
	if err != nil || res.App.Workdir != want || !slices.Contains(res.Notes, missingWarning(want)) {
		t.Fatalf("static dry run: %+v notes %q, err = %v", res.App, res.Notes, err)
	}
	if apps, _ := ssvc.Apps.List(bg); len(apps) != 0 {
		t.Fatalf("the dry run stored %d apps", len(apps))
	}
	if res, err = ssvc.Apps.Publish(bg, PublishRequest{Name: "daily", StaticPath: site, NoExpose: true, Workdir: given}); err != nil || res.App.Workdir != want {
		t.Fatalf("static publish: %+v, err = %v", res.App, err)
	}
	if a, err := ssvc.Apps.Get(bg, "daily"); err != nil || a.Workdir != want {
		t.Fatalf("static stored %q, want %q (%v)", a.Workdir, want, err)
	}
}
