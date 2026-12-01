package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

// TestPutMetaWorkdir: PUT /api/apps/{id}/meta takes workdir as the CLI and
// MCP do; the context route, which the settings page and the agent prompt
// read, answers with it, and dry_run plans it.
func TestPutMetaWorkdir(t *testing.T) {
	env := newV1Env(t)
	if _, err := env.svc.Apps.Publish(context.Background(), service.PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	meta := func(body string) (int, []byte) {
		t.Helper()
		return do(t, http.MethodPut, env.srv.URL+"/api/apps/demo/meta", body)
	}
	stored := func() string {
		t.Helper()
		code, body := get(t, env.srv.URL+"/api/apps/demo/context")
		var c service.AppContext
		if code != http.StatusOK || json.Unmarshal(body, &c) != nil {
			t.Fatalf("context: status %d body %s", code, body)
		}
		return c.Workdir
	}

	// Registering one; the result warns that it is not on this disk.
	code, body := meta(`{"workdir":"/home/user/apps/demo"}`)
	var res service.WriteResult[service.HomeApp]
	if code != http.StatusOK || json.Unmarshal(body, &res) != nil || res.ChangeID == "" || len(res.Warnings) != 1 ||
		!strings.Contains(res.Warnings[0], "代码目录 /home/user/apps/demo 在这台机器上不存在") {
		t.Fatalf("meta: status %d body %s", code, body)
	}
	if stored() != "/home/user/apps/demo" {
		t.Fatalf("context workdir = %q", stored())
	}

	// A dry run plans it and writes nothing.
	code, body = meta(`{"workdir":"/opt/demo","dry_run":true}`)
	var after struct {
		Workdir string `json:"workdir"`
	}
	if code != http.StatusOK || json.Unmarshal(body, &res) != nil || res.Status != service.StatusDryRun || res.Plan == nil ||
		json.Unmarshal(res.Plan.After, &after) != nil || after.Workdir != "/opt/demo" {
		t.Fatalf("dry run: status %d body %s", code, body)
	}
	if stored() != "/home/user/apps/demo" {
		t.Fatalf("the dry run stored %q", stored())
	}

	// A relative path is refused with the usual envelope.
	code, body = meta(`{"workdir":"apps/demo"}`)
	if code != http.StatusBadRequest || !strings.Contains(string(body), `"code":"invalid_workdir"`) {
		t.Fatalf("relative: status %d body %s", code, body)
	}
}
