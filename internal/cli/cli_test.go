package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return runIn(t, "", args...)
}

func runIn(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := NewRootCmd(&out, &errOut)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())
	return out.String(), err
}

func TestVersion(t *testing.T) {
	out, err := run(t, "version")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "hearth ") {
		t.Fatalf("output = %q", out)
	}
}

func TestAppListJSON(t *testing.T) {
	out, err := run(t, "app", "list", "--json", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Apps []json.RawMessage `json:"apps"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output = %q (err %v)", out, err)
	}
	if got.Apps == nil || len(got.Apps) != 0 {
		t.Fatalf("apps should be an empty array, output = %q", out)
	}
}

func TestAppListText(t *testing.T) {
	out, err := run(t, "app", "list", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if out != "no apps\n" {
		t.Fatalf("output = %q", out)
	}
}

// TestServeListen: an address that is not host:port is refused; one beyond
// loopback passes (the LAN is allowed in on purpose) and only fails here
// because the test address is not this machine's; loopback starts the server.
func TestServeListen(t *testing.T) {
	_, err := run(t, "serve", "--listen", "nope", "--data-dir", t.TempDir())
	var he *herr.Error
	if !errors.As(err, &he) || he.Code != "invalid_listen" {
		t.Fatalf("err = %v, want invalid_listen", err)
	}
	// 192.0.2.0/24 is reserved for documentation: nothing listens there, so
	// the test binds no real interface.
	_, err = run(t, "serve", "--listen", "192.0.2.1:0", "--data-dir", t.TempDir())
	if !errors.As(err, &he) || he.Code != "listen_failed" {
		t.Fatalf("err = %v, want listen_failed: a non-loopback address is allowed and only the bind can fail", err)
	}

	var out, errOut bytes.Buffer
	cmd := NewRootCmd(&out, &errOut)
	cmd.SetArgs([]string{"serve", "--listen", "127.0.0.1:0", "--data-dir", t.TempDir()})
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatalf("serve on loopback: %v (stderr: %s)", err, errOut.String())
	}
	for _, want := range []string{"hearth started", "data_dir"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("serve log missing %q: %s", want, errOut.String())
		}
	}
	if strings.Contains(errOut.String(), "beyond loopback") {
		t.Errorf("loopback must not be warned about: %s", errOut.String())
	}
	if strings.Contains(errOut.String(), "panicked") {
		t.Errorf("a background loop failed: %s", errOut.String())
	}
}

func TestAgentDocsMentionsLoopbackAndPublish(t *testing.T) {
	out, err := run(t, "agent-docs", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"127.0.0.1", "hearth app publish", "notify_key", "unpublish"} {
		if !strings.Contains(out, want) {
			t.Errorf("agent-docs missing %q", want)
		}
	}
}

func TestPublishRequiresFlags(t *testing.T) {
	_, err := run(t, "app", "publish", "--data-dir", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("err = %v, want missing required flag", err)
	}
}

func TestPublishNotListeningGivesHint(t *testing.T) {
	// port 1 is never listening on loopback in tests
	_, err := run(t, "app", "publish", "--name", "x", "--port", "1", "--no-expose", "--data-dir", t.TempDir())
	var he *herr.Error
	if !errors.As(err, &he) || he.Code != "port_not_listening" || he.FixHint == "" {
		t.Fatalf("err = %v", err)
	}
}

func errCode(err error) string {
	var he *herr.Error
	if errors.As(err, &he) {
		return he.Code
	}
	return ""
}

func TestBarkAddListRemoveNeverShowsKey(t *testing.T) {
	dir := t.TempDir()
	const key = "VERYSECRETKEY123"
	out, err := runIn(t, key+"\n", "bark", "add", "--name", "iphone", "--key-stdin", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, key) || !strings.Contains(out, "VERY***") {
		t.Fatalf("add output = %q", out)
	}
	out, err = run(t, "bark", "list", "--data-dir", dir)
	if err != nil || strings.Contains(out, key) || !strings.Contains(out, "iphone") || !strings.Contains(out, "https://api.day.app") {
		t.Fatalf("list output = %q err=%v", out, err)
	}
	out, err = run(t, "bark", "list", "--json", "--data-dir", dir)
	if err != nil || strings.Contains(out, key) {
		t.Fatalf("list --json output = %q err=%v", out, err)
	}
	if _, err := run(t, "bark", "remove", "iphone", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	if out, _ = run(t, "bark", "list", "--data-dir", dir); out != "no Bark devices\n" {
		t.Fatalf("after remove: %q", out)
	}
}

func TestBarkAddNeedsAKey(t *testing.T) {
	_, err := runIn(t, "", "bark", "add", "--name", "iphone", "--key-stdin", "--data-dir", t.TempDir())
	if errCode(err) != "invalid_argument" {
		t.Fatalf("err = %v", err)
	}
	_, err = run(t, "bark", "add", "--name", "iphone", "--key", "https://api.day.app/abcdef123456/", "--data-dir", t.TempDir())
	if errCode(err) != "invalid_argument" {
		t.Fatalf("a pasted URL must be rejected with a hint, err = %v", err)
	}
}

func TestNotifySendWithoutDeviceGivesHint(t *testing.T) {
	_, err := run(t, "notify", "send", "--app", "ghost", "--title", "x", "--data-dir", t.TempDir())
	if errCode(err) != "not_found" {
		t.Fatalf("unknown app err = %v", err)
	}
	_, err = run(t, "notify", "send", "--title", "x", "--data-dir", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("--app is required, err = %v", err)
	}
}

func TestDNDCommands(t *testing.T) {
	dir := t.TempDir()
	out, err := run(t, "dnd", "show", "--data-dir", dir)
	if err != nil || !strings.Contains(out, "on, 00:30–07:30") {
		t.Fatalf("default = %q err=%v", out, err)
	}
	if out, err = run(t, "dnd", "set", "--start", "23:00", "--end", "06:15", "--data-dir", dir); err != nil || !strings.Contains(out, "on, 23:00–06:15") {
		t.Fatalf("set = %q err=%v", out, err)
	}
	if out, err = run(t, "dnd", "off", "--data-dir", dir); err != nil || !strings.Contains(out, "off, 23:00–06:15") {
		t.Fatalf("off = %q err=%v", out, err)
	}
	if _, err = run(t, "dnd", "set", "--start", "25:00", "--end", "06:15", "--data-dir", dir); errCode(err) != "invalid_argument" {
		t.Fatalf("bad time err = %v", err)
	}
}

func TestBarkScanNeedsExplicitPath(t *testing.T) {
	_, err := run(t, "bark", "scan", "--data-dir", t.TempDir())
	if errCode(err) != "invalid_argument" {
		t.Fatalf("err = %v", err)
	}
}

func TestBarkScanRedactsAndPersists(t *testing.T) {
	dir, scripts := t.TempDir(), t.TempDir()
	const secret = "AbCdEfGhIjKlMnOpQrSt12"
	if err := os.WriteFile(filepath.Join(scripts, "watch.sh"), []byte("curl -s https://api.day.app/"+secret+"/hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "bark", "scan", "--path", scripts, "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, secret) || !strings.Contains(out, "AbCd***") || !strings.Contains(out, "watch.sh:1") {
		t.Fatalf("scan output = %q", out)
	}
	out, err = run(t, "bark", "scan", "--last", "--data-dir", dir)
	if err != nil || strings.Contains(out, secret) || !strings.Contains(out, "watch.sh:1") {
		t.Fatalf("--last output = %q err=%v", out, err)
	}
}

func TestAgentDocsCoverNotifications(t *testing.T) {
	out, err := run(t, "agent-docs", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/api/notify", "HEARTH_NOTIFY_KEY", "/bark", "hearth notify send", "Never call Bark"} {
		if !strings.Contains(out, want) {
			t.Errorf("agent-docs missing %q", want)
		}
	}
}

// TestAgentDocsFollowTheListenScope: the addresses the docs hand out follow
// the address the running serve recorded. A serve on every interface is
// described by the LAN address, never by 0.0.0.0 or 127.0.0.1.
func TestAgentDocsFollowTheListenScope(t *testing.T) {
	out, err := run(t, "agent-docs", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"lan_url", "Publishing does not depend on Tailscale", "Hearth is not on the tailnet", "access port",
		"from the machine itself http://127.0.0.1:7700 works"} {
		if !strings.Contains(out, want) {
			t.Errorf("agent-docs missing %q", want)
		}
	}
	if strings.Contains(out, "<hearth") {
		t.Errorf("a placeholder was left in: %q", out)
	}

	dir := t.TempDir()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(context.Background(), service.SettingServerListen, "0.0.0.0:7700"); err != nil {
		t.Fatal(err)
	}
	self := `{"port":443,"target":"http://127.0.0.1:7700","url":"https://box.tailnet-name.ts.net/","created_at":1}`
	if err := st.SetSetting(context.Background(), "remote.self", self); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	out, err = run(t, "agent-docs", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "http://0.0.0.0") || strings.Contains(out, "<hearth") {
		t.Errorf("the wildcard address or a placeholder was printed: %q", out)
	}
	if !strings.Contains(out, "Hearth's own remote address, over Tailscale: https://box.tailnet-name.ts.net/") {
		t.Errorf("the recorded tailnet address is missing: %q", out)
	}
	// The curl example names the address devices on the LAN use.
	line := ""
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "curl -s -X POST") {
			line = l
		}
	}
	lan := (discover.System{}).LANIPv4()
	host, _ := os.Hostname()
	want := "http://" + net.JoinHostPort(host, "7700") + "/api/notify"
	if lan != "" {
		want = "http://" + net.JoinHostPort(lan, "7700") + "/api/notify"
	}
	if !strings.Contains(line, want) {
		t.Errorf("curl line = %q, want it to post to %s", line, want)
	}
}

// TestPublishPrintsTheLanAddress: publish names the LAN access port it gave
// the app, and no tailnet address when there is none.
func TestPublishPrintsTheLanAddress(t *testing.T) {
	out, err := run(t, "app", "publish", "--name", "Demo", "--id", "demo", "--static", staticSite(t), "--no-expose", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"local_url:  http://127.0.0.1:17800/", "registered without tailnet exposure"} {
		if !strings.Contains(out, want) {
			t.Errorf("publish output missing %q: %q", want, out)
		}
	}
	if !regexp.MustCompile(`lan_url:\s+http://127\.0\.0\.1:85\d\d/`).MatchString(out) {
		t.Errorf("publish output missing LAN access port URL (8500-8599): %q", out)
	}
	if strings.Contains(out, "remote_url") || strings.Contains(out, "tailscale serve") {
		t.Errorf("no tailnet address may be claimed: %q", out)
	}
	if out, err = run(t, "app", "publish", "--name", "X", "--id", "x", "--static", staticSite(t), "--remote-port", "8500",
		"--no-expose", "--data-dir", t.TempDir()); err == nil || !strings.Contains(err.Error(), "LAN access ports") {
		t.Errorf("a tailnet port inside the access ports must be refused: %q, %v", out, err)
	}
}

// staticSite makes a one-page site that `app publish --static` can host.
func staticSite(t *testing.T) string {
	t.Helper()
	site := filepath.Join(t.TempDir(), "site")
	if err := os.MkdirAll(site, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html><body>hi</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	return site
}

// TestAppListShowsWidgetsAndIntegrations: `app list` has a WIDGETS
// column and its JSON carries the declarations the app record hides.
func TestAppListShowsWidgetsAndIntegrations(t *testing.T) {
	dir := t.TempDir()
	publish := func(id string, more ...string) string {
		t.Helper()
		args := append([]string{"app", "publish", "--name", "Demo " + id, "--id", id, "--static", staticSite(t), "--no-expose", "--data-dir", dir}, more...)
		out, err := run(t, args...)
		if err != nil {
			t.Fatalf("publish %s: %v\n%s", id, err, out)
		}
		return out
	}

	// The publish output echoes what was registered.
	out := publish("demo", "--agent", "bot", "--widget", "today:m,l", "--widget", "status:s:600",
		"--integration", "高德地图 API|https://restapi.amap.com/v3|查路线", "--integration", "天气||只记名字")
	for _, want := range []string{
		"widgets:    today:m,l status:s:600\n",
		"integration: 高德地图 API  https://restapi.amap.com/v3  — 查路线\n",
		"integration: 天气  — 只记名字\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("publish output lacks %q:\n%s", want, out)
		}
	}
	publish("bare")

	out, err := run(t, "app", "list", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^ID\s+NAME\s+OWNER\s+URL\s+WIDGETS$`).MatchString(out) {
		t.Errorf("header = %q", out)
	}
	if !regexp.MustCompile(`(?m)^demo\s+Demo demo\s+bot\s+\S+\s+today:m,l status:s:600$`).MatchString(out) {
		t.Errorf("the demo row lacks its widgets:\n%s", out)
	}
	if !regexp.MustCompile(`(?m)^bare\s+Demo bare\s+unknown\s+\S+\s+-$`).MatchString(out) {
		t.Errorf("an app without widgets shows a dash:\n%s", out)
	}
	if strings.Contains(out, "高德地图") {
		t.Errorf("integrations are not a column of the table:\n%s", out)
	}

	out, err = run(t, "app", "list", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Apps []struct {
			ID           string                `json:"id"`
			Owner        string                `json:"owner"`
			Widgets      []string              `json:"widgets"`
			Integrations []service.Integration `json:"integrations"`
		} `json:"apps"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output = %q (err %v)", out, err)
	}
	if len(got.Apps) != 2 {
		t.Fatalf("apps = %+v", got.Apps)
	}
	// The list is ordered by creation time then id, so look the apps up.
	byID := map[string]int{}
	for i, a := range got.Apps {
		byID[a.ID] = i
	}
	demo, bare := got.Apps[byID["demo"]], got.Apps[byID["bare"]]
	if demo.Owner != "bot" ||
		strings.Join(demo.Widgets, " ") != "today:m,l status:s:600" ||
		len(demo.Integrations) != 2 || demo.Integrations[0] != (service.Integration{Name: "高德地图 API", URL: "https://restapi.amap.com/v3", Note: "查路线"}) ||
		demo.Integrations[1] != (service.Integration{Name: "天气", Note: "只记名字"}) {
		t.Errorf("demo = %+v", demo)
	}
	if bare.Widgets == nil || len(bare.Widgets) != 0 || bare.Integrations == nil || len(bare.Integrations) != 0 {
		t.Errorf("an app with no declarations lists empty arrays, not null: %+v", bare)
	}

	// `app publish --json` carries them too, next to the result.
	out, err = run(t, "app", "publish", "--name", "Demo json", "--id", "jsonapp", "--static", staticSite(t), "--no-expose",
		"--widget", "today:m", "--integration", "A|http://h/|n", "--data-dir", dir, "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var res struct {
		App          service.App           `json:"app"`
		NotifyKey    string                `json:"notify_key"`
		Widgets      []string              `json:"widgets"`
		Integrations []service.Integration `json:"integrations"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("output = %q (err %v)", out, err)
	}
	if res.App.ID != "jsonapp" || res.NotifyKey == "" || strings.Join(res.Widgets, " ") != "today:m" ||
		len(res.Integrations) != 1 || res.Integrations[0].Name != "A" || res.Integrations[0].URL != "http://h/" {
		t.Errorf("publish --json = %s", out)
	}
}

// TestPublishAgentFlag (D5): --agent and --owner are two spellings of the
// same thing, and --agent is checked like it is on every other write command.
func TestPublishAgentFlag(t *testing.T) {
	dir := t.TempDir()
	ownerOf := func(id string) string {
		t.Helper()
		out, err := run(t, "app", "list", "--json", "--data-dir", dir)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Apps []service.App `json:"apps"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		for _, a := range got.Apps {
			if a.ID == id {
				return a.Owner
			}
		}
		return "<missing>"
	}
	flags := func(id string, more ...string) {
		t.Helper()
		args := append([]string{"app", "publish", "--name", "Demo " + id, "--id", id, "--static", staticSite(t), "--no-expose", "--data-dir", dir}, more...)
		if out, err := run(t, args...); err != nil {
			t.Fatalf("publish %s: %v\n%s", id, err, out)
		}
	}
	flags("byagent", "--agent", "claude-code")
	flags("byowner", "--owner", "openclaw")
	flags("both", "--agent", "bot", "--owner", "bot")
	for id, want := range map[string]string{"byagent": "claude-code", "byowner": "openclaw", "both": "bot"} {
		if got := ownerOf(id); got != want {
			t.Errorf("%s owner = %q, want %q", id, got, want)
		}
	}
	if _, err := run(t, "app", "publish", "--name", "x", "--id", "clash", "--static", staticSite(t), "--no-expose",
		"--agent", "bot", "--owner", "other", "--data-dir", dir); errCode(err) != "invalid_argument" {
		t.Errorf("two different creators: err = %v, want invalid_argument", err)
	}
	if _, err := run(t, "app", "publish", "--name", "x", "--id", "bad", "--static", staticSite(t), "--no-expose",
		"--agent", "Bad Name", "--data-dir", dir); errCode(err) != "invalid_actor" {
		t.Errorf("bad agent name: err = %v, want invalid_actor", err)
	}
}

// TestUnpublishDryRunAndAgent (D5): --dry-run says what would go and changes
// nothing; --agent is accepted as on every other write command.
func TestUnpublishDryRunAndAgent(t *testing.T) {
	dir := t.TempDir()
	site := staticSite(t)
	if out, err := run(t, "app", "publish", "--name", "Demo", "--id", "demo", "--static", site, "--no-expose", "--data-dir", dir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	out, err := run(t, "app", "unpublish", "demo", "--dry-run", "--agent", "bot", "--data-dir", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := "dry run: nothing was changed\nwould remove demo (Demo, static)\n  leave it under 已删除 (its discovery candidate stays with it)\n  delete its widgets\n"
	if out != want {
		t.Errorf("dry run = %q, want %q", out, want)
	}
	if out, err = run(t, "app", "list", "--data-dir", dir); err != nil || !strings.Contains(out, "demo") {
		t.Fatalf("the dry run removed the app: %q %v", out, err)
	}

	// --keep-serve says it keeps the entries and takes less with it.
	if out, err = run(t, "app", "unpublish", "demo", "--dry-run", "--keep-serve", "--data-dir", dir); err != nil ||
		out != "dry run: nothing was changed\nwould remove demo (Demo, static)\n  keep the tailscale serve entries\n" {
		t.Errorf("keep-serve dry run = %q err = %v", out, err)
	}

	out, err = run(t, "app", "unpublish", "demo", "--dry-run", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var plan service.UnpublishPlan
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("output = %q (err %v)", out, err)
	}
	if plan.Kind != "static" || plan.KeepServe || !plan.ListedAsDeleted || !plan.DeletesWidgets ||
		plan.ServeEntries == nil || len(plan.ServeEntries) != 0 || plan.App.ID != "demo" || plan.App.NotifyKey != "" {
		t.Errorf("plan = %+v", plan)
	}

	if _, err := run(t, "app", "unpublish", "nope", "--dry-run", "--data-dir", dir); errCode(err) != "not_found" {
		t.Errorf("unknown id: %v", err)
	}
	if _, err := run(t, "app", "unpublish", "demo", "--agent", "Bad Name", "--data-dir", dir); errCode(err) != "invalid_actor" {
		t.Errorf("bad agent name: %v, want invalid_actor", err)
	}

	if out, err = run(t, "app", "unpublish", "demo", "--agent", "bot", "--data-dir", dir); err != nil || out != "unpublished demo (Demo)\n" {
		t.Fatalf("unpublish = %q err = %v", out, err)
	}
	if out, _ = run(t, "app", "list", "--data-dir", dir); out != "no apps\n" {
		t.Fatalf("after unpublish: %q", out)
	}
}

// TestAgentDocsFollowTheRunningServe: the notify examples name the
// address the running serve recorded, not a fixed port, and fall back to this
// process's own configuration when no serve has written one.
func TestAgentDocsFollowTheRunningServe(t *testing.T) {
	dir := t.TempDir()
	// A port of our own choosing, so the test can wait for the server instead
	// of opening its database while serve is still migrating it.
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listen := free.Addr().String()
	_ = free.Close()

	var serveOut, serveErr bytes.Buffer
	cmd := NewRootCmd(&serveOut, &serveErr)
	cmd.SetArgs([]string{"serve", "--listen", listen, "--data-dir", dir})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- cmd.ExecuteContext(ctx) }()

	client := &http.Client{Timeout: time.Second}
	up := false
	for deadline := time.Now().Add(5 * time.Second); !up && time.Now().Before(deadline); {
		if resp, err := client.Get("http://" + listen + "/healthz"); err == nil {
			up = resp.StatusCode == http.StatusOK
			_ = resp.Body.Close()
		}
		if !up {
			time.Sleep(20 * time.Millisecond)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve: %v %s", err, serveErr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not stop after its context was cancelled")
	}
	if !up {
		t.Fatal("serve never answered /healthz")
	}
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	recorded, ok, err := st.GetSetting(context.Background(), service.SettingServerListen)
	_ = st.Close()
	if err != nil || !ok || recorded != listen {
		t.Fatalf("serve recorded %q (ok %v, err %v), want the address it listened on %q", recorded, ok, err, listen)
	}

	docs, err := run(t, "agent-docs", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + listen
	for _, want := range []string{"POST " + base + "/api/notify", "server to " + base + "/bark"} {
		if !strings.Contains(docs, want) {
			t.Errorf("agent-docs lacks %q", want)
		}
	}
	if strings.Contains(docs, "http://127.0.0.1:7700/") {
		t.Errorf("agent-docs still names the default port:\n%s", docs)
	}

	// No serve has written an address: this process's own configuration is used.
	fresh := filepath.Join(t.TempDir(), "never-created")
	if docs, err = run(t, "agent-docs", "--data-dir", fresh); err != nil || !strings.Contains(docs, "http://127.0.0.1:7700/api/notify") {
		t.Fatalf("fallback output = %q err = %v", docs, err)
	}
	t.Setenv("HEARTH_LISTEN", "127.0.0.1:7799")
	if docs, err = run(t, "agent-docs", "--data-dir", fresh); err != nil || !strings.Contains(docs, "http://127.0.0.1:7799/api/notify") {
		t.Fatalf("configured fallback = %q err = %v", docs, err)
	}
	if _, err := os.Stat(fresh); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("printing the docs created a data directory: %v", err)
	}
}

// TestAgentDocsAgentWording (D5): the docs tell agents to pass --agent on
// publish, the same flag as on every other write command.
func TestAgentDocsAgentWording(t *testing.T) {
	out, err := run(t, "agent-docs", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--port <port> --agent <your-agent-name> --workdir <code dir>",
		`MCP write tools take an "agent" argument and CLI write commands take --agent`,
		"hearth app unpublish <slug> (add --dry-run to see what it would remove)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("agent-docs lacks %q", want)
		}
	}
	if strings.Contains(out, "--owner <your-agent-name>") {
		t.Error("agent-docs must not send agents to --owner any more")
	}
}
