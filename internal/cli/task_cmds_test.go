package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// seedTaskCLIApp inserts one app into a fresh data dir and returns its path.
func seedTaskCLIApp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.InsertApp(context.Background(), store.App{
		ID: "weather", HostID: "local", Name: "天气", Kind: "link", Source: "link",
		Owner: "user", Status: "active", URL: "http://192.168.1.10:8080/", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTaskOpenText(t *testing.T) {
	dir := seedTaskCLIApp(t)
	// Nothing listens where the command's listen setting points, so the
	// briefing correctly opens with the serve-down sentence.
	out, err := run(t, "task", "open", "weather", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"hearth serve 没有在", "app_id: weather", "## 2. 数据通道", "## 3. 执行步骤", "## 5. 完成标准"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

func TestTaskOpenJSON(t *testing.T) {
	dir := seedTaskCLIApp(t)
	out, err := run(t, "task", "open", "weather", "--size", "l", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var res service.TaskOpenResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("output = %q (err %v)", out, err)
	}
	if res.App != "weather" || res.Size != "l" || res.Text == "" {
		t.Fatalf("result = %+v", res)
	}
}

func TestTaskOpenRefusesMissingDataDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")
	_, err := run(t, "task", "open", "weather", "--data-dir", dir)
	if err == nil {
		t.Fatal("expected an error for a data dir without a database")
	}
	if _, serr := os.Stat(dir); serr == nil {
		t.Fatal("the data dir was created by a read-only command")
	}
}

func TestTaskOpenUnknownApp(t *testing.T) {
	dir := seedTaskCLIApp(t)
	_, err := run(t, "task", "open", "nope", "--data-dir", dir)
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v, want not_found naming the app", err)
	}
}

// seedCheckApp inserts an app with a Hearth-hosted page widget and returns
// the data dir.
func seedCheckApp(t *testing.T, html string) string {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.InsertApp(context.Background(), store.App{
		ID: "weather", HostID: "local", Name: "天气", Kind: "link", Source: "link",
		Owner: "user", Status: "active", URL: "http://192.168.1.10:8080/", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	// The write goes through the service so the page installs and the lint
	// record lands like it would for a real agent.
	st2, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st2.Close() }()
	svc := service.New(service.Deps{Store: st2, DataDir: dir, NotifyBase: "http://127.0.0.1:7700"})
	if _, err := svc.UI.UpsertWidget(context.Background(), service.AgentActor("openclaw"), "weather", service.WidgetUpsertRequest{
		Name: "status", Source: "page", Sizes: []uikit.Size{uikit.SizeM}, Refresh: 60, HTML: html,
	}, false); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTaskCheckExitCodes(t *testing.T) {
	dir := seedCheckApp(t, "<!doctype html><html><head><style>.w{display:flex;color:var(--t1);min-width:0}</style></head><body><div class=\"w\">hi</div></body></html>")
	out, err := run(t, "task", "check", "weather", "status", "--data-dir", dir)
	var ex exitError
	if err != nil && !errors.As(err, &ex) {
		t.Fatalf("err = %v", err)
	}
	// Nothing listens on 7700: the hosted-page probe fails, the measurement
	// is missing, so the verdict is FAIL and the exit code 1.
	if !strings.Contains(out, "FAIL") || !strings.Contains(out, "实测 m") {
		t.Fatalf("output =\n%s", out)
	}
	if !errors.As(err, &ex) || ex.code != 1 {
		t.Fatalf("err = %v, want exit code 1", err)
	}
}

func TestWidgetScaffoldCmd(t *testing.T) {
	// Without --app the placeholders stay and no data dir is needed.
	out, err := run(t, "widget", "scaffold", "--size", "l")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "<app_id>") || !strings.Contains(out, "逻辑画布 436×436") {
		t.Fatalf("scaffold =\n%.300s", out)
	}
	// With --app the first integration of a seeded app fills the path.
	dir := seedTaskCLIApp(t)
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st2, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st2.Close() }()
	svc := service.New(service.Deps{Store: st2, DataDir: t.TempDir()})
	if _, err := svc.UI.SetMeta(context.Background(), service.AgentActor("openclaw"), "weather", service.AppMetaPatch{
		Integrations: &[]service.Integration{{Name: "天气接口", URL: "http://127.0.0.1:8081/api"}},
	}, false); err != nil {
		t.Fatal(err)
	}
	out, err = run(t, "widget", "scaffold", "--size", "m", "--app", "weather", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "/api/apps/weather/integrations/%E5%A4%A9%E6%B0%94%E6%8E%A5%E5%8F%A3/proxy/") {
		t.Fatalf("scaffold should carry the integration path:\n%.300s", out)
	}
}

var agentDocTopicNames = []string{"publish", "notify", "layout", "widgets", "checks", "preview", "official", "tasks", "integrations"}

// Without --topic the whole document comes out; with one, only that section
// (plus the footer), and the checklist defers to task check.
func TestAgentDocsTopics(t *testing.T) {
	full, err := run(t, "agent-docs", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	headings := map[string]string{
		"publish": "## 在本机发布网页应用", "notify": "## 发送通知与有状态提醒",
		"layout": "## 主屏布局、外观与工具总览", "widgets": "## 主屏多尺寸组件规范",
		"checks": "## 托管页静态检查与浏览器实测", "preview": "## 交互预览页规范",
		"official": "## 内置官方应用", "tasks": "## Agent 任务闭环工具", "integrations": "## 数据来源与只读代理集成",
	}
	for _, topic := range agentDocTopicNames {
		heading := headings[topic]
		if !strings.Contains(full, heading) {
			t.Errorf("full docs lack the %s heading", topic)
		}
		out, err := run(t, "agent-docs", "--topic", topic, "--data-dir", t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, heading) {
			t.Errorf("--topic %s lacks its own heading %q", topic, heading)
		}
		for _, other := range agentDocTopicNames {
			if other == topic {
				continue
			}
			otherHeading := headings[other]
			if strings.Contains(out, otherHeading) {
				t.Errorf("--topic %s leaks %q", topic, otherHeading)
			}
		}
	}
	// An unknown topic returns an error listing valid topics.
	_, err = run(t, "agent-docs", "--topic", "nope", "--data-dir", t.TempDir())
	if err == nil {
		t.Fatal("unknown topic should return an error")
	}
	for _, topic := range agentDocTopicNames {
		if !strings.Contains(err.Error(), topic) {
			t.Errorf("unknown topic error %q missing valid topic %q", err.Error(), topic)
		}
	}
	// The checklist is task check's now, not a curl one-liner.
	checks, err := run(t, "agent-docs", "--topic", "checks", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(checks, "hearth task check <app_id> <name>") {
		t.Errorf("checklist should defer to task check:\n%.200s", checks)
	}
	if strings.Contains(checks, `curl -sf "<preview_url>"`) {
		t.Error("checklist still tells the agent to curl the preview address")
	}
}

// The help texts name the task entry points and the --query flag.
func TestHelpTextsMentionTaskFlow(t *testing.T) {
	out, err := run(t, "app", "api", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "--query") || !strings.Contains(out, "never into the path") {
		t.Fatalf("app api help =\n%s", out)
	}
	out, err = run(t, "app", "widget", "set", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"hearth task open <app_id>", "hearth task check"} {
		if !strings.Contains(out, want) {
			t.Fatalf("app widget set help lacks %q:\n%s", want, out)
		}
	}
}

func TestTaskOpenPublishAndTicket(t *testing.T) {
	dir := seedTaskCLIApp(t)
	pubOut, err := run(t, "task", "open", "--task", "publish", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pubOut, "新建并发布网页应用") || !strings.Contains(pubOut, "weather") {
		t.Fatalf("publish task open output unexpected:\n%s", pubOut)
	}

	// Open by ticket (using hostname-based instance code when instance.id is not persisted)
	host, _ := os.Hostname()
	inst := service.TicketInstanceCode(host)
	ticket, err := service.EncodeTicket(service.Ticket{Task: service.TaskWidget, Size: uikit.SizeM, Instance: inst, AppID: "weather"})
	if err != nil {
		t.Fatal(err)
	}
	tkOut, err := run(t, "task", "open", ticket, "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tkOut, "app_id: weather") {
		t.Fatalf("ticket task open output unexpected:\n%s", tkOut)
	}
}
