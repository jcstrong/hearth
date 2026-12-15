package cli

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/store"
)

func TestSkillCmdWithoutDBDoesNotCreateDataDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")
	out, err := run(t, "skill", "--data-dir", dir)
	if err != nil {
		t.Fatalf("skill without db: %v", err)
	}
	if _, serr := os.Stat(dir); serr == nil {
		t.Fatal("hearth skill created data-dir when no db existed")
	}
	for _, want := range []string{"name: hearth", "## 1. 接入与跨机自愈", "宿主机本机", "安装 Hearth", "持久化本 Skill", "即使用户未提及 Hearth", "--port <port>", "--t1", "--card-2", "## 当前宿主机信息", "本机 MCP 启动命令（stdio", " mcp"} {
		if !strings.Contains(out, want) {
			t.Fatalf("skill output missing %q:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"--fg", "--local http://", "claude mcp add"} {
		if strings.Contains(out, unwanted) {
			t.Fatalf("skill output should not contain %q:\n%s", unwanted, out)
		}
	}
}

func TestSkillCmdWithDB(t *testing.T) {
	dir := seedTaskCLIApp(t)
	out, err := run(t, "skill", "--data-dir", dir)
	if err != nil {
		t.Fatalf("skill with db: %v", err)
	}
	if !strings.Contains(out, "## 当前宿主机信息") || !strings.Contains(out, "局域网地址：") {
		t.Fatalf("skill output missing host info:\n%s", out)
	}
}

func TestAppPublishIntegrationKeyFlags(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	t.Setenv("TEST_PUBLISH_API_KEY", "secret-from-env-9876")
	out, err := run(t, "app", "publish",
		"--name", "KeyApp",
		"--id", "keyapp",
		"--port", port,
		"--no-expose",
		"--integration", "MyAPI|http://127.0.0.1:"+port+"|api|bearer",
		"--integration-key-env", "MyAPI=TEST_PUBLISH_API_KEY",
		"--json",
		"--data-dir", dir,
	)
	if err != nil {
		t.Fatalf("app publish with integration-key-env: %v", err)
	}
	if strings.Contains(out, "secret-from-env-9876") {
		t.Fatalf("publish JSON leaked plaintext secret:\n%s", out)
	}
	if !strings.Contains(out, `"key_hint": "se…9876 (20)"`) {
		t.Fatalf("publish JSON missing masked key_hint:\n%s", out)
	}

	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	secrets, err := st.Reads().IntegrationSecrets(context.Background(), "keyapp")
	if err != nil {
		t.Fatal(err)
	}
	if secrets["MyAPI"] != "secret-from-env-9876" {
		t.Fatalf("stored secret = %q, want secret-from-env-9876", secrets["MyAPI"])
	}
}
