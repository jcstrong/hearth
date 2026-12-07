package mcpserver

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPAppNotifyKeyAndDedupe(t *testing.T) {
	cs, _ := connectV1(t)
	ctx := context.Background()

	// Create a link app (has no notify_key initially).
	addRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "app_add_link",
		Arguments: map[string]any{
			"agent": "openclaw",
			"name":  "进京证",
			"url":   "http://192.168.1.50:5111/",
		},
	})
	if err != nil || addRes.IsError {
		t.Fatalf("app_add_link err=%v res=%+v", err, addRes)
	}
	var added struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(text(t, addRes)), &added); err != nil {
		t.Fatal(err)
	}

	// app_notify_key issues a key for the link app.
	kRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_notify_key",
		Arguments: map[string]any{"agent": "openclaw", "app_id": added.ID},
	})
	if err != nil || kRes.IsError {
		t.Fatalf("app_notify_key err=%v res=%+v", err, kRes)
	}
	var kOut struct {
		NotifyKey string `json:"notify_key"`
		Endpoint  string `json:"endpoint"`
	}
	if err := json.Unmarshal([]byte(text(t, kRes)), &kOut); err != nil || kOut.NotifyKey == "" || kOut.Endpoint == "" {
		t.Fatalf("kOut = %+v, err = %v", kOut, err)
	}

	// Calling notify twice with same dedupe_key deduplicates the second call.
	n1, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "notify",
		Arguments: map[string]any{
			"app_id":     added.ID,
			"title":      "明日到期",
			"url":        "/?renew=1",
			"dedupe_key": "jjz-d1",
		},
	})
	if err != nil || n1.IsError {
		t.Fatalf("notify 1 err=%v res=%+v", err, n1)
	}
	n2, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "notify",
		Arguments: map[string]any{
			"app_id":     added.ID,
			"title":      "明日到期",
			"url":        "/?renew=1",
			"dedupe_key": "jjz-d1",
		},
	})
	if err != nil || n2.IsError {
		t.Fatalf("notify 2 err=%v res=%+v", err, n2)
	}
	var nr struct {
		Deduplicated bool `json:"deduplicated"`
		NoOutlet     bool `json:"no_outlet"`
	}
	if err := json.Unmarshal([]byte(text(t, n2)), &nr); err != nil || !nr.Deduplicated {
		t.Fatalf("notify 2 result = %q, err = %v", text(t, n2), err)
	}
}
