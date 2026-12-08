package mcpserver

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

// notifyAnswer is the part of the notify tool's answer these tests read.
type notifyAnswer struct {
	ID           int64 `json:"id"`
	Deduplicated bool  `json:"deduplicated"`
	NoOutlet     bool  `json:"no_outlet"`
}

// connectWithDevice is connectV1 with a Bark device behind the test outlet, so
// that a notification is delivered and not only recorded.
func connectWithDevice(t *testing.T) (*mcp.ClientSession, *fakeOutlet) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	fo := &fakeOutlet{}
	svc := service.New(service.Deps{Store: st, Outlet: fo, Tailnet: &memTailnet{raw: "{}"}, Prober: prober{}})
	if _, err := svc.Notify.AddDevice(ctx, "iphone", "DEVICEKEY123456", ""); err != nil {
		t.Fatal(err)
	}
	srv := New(Static(svc))
	ct, stt := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, stt, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs, fo
}

// addLinkWithNotifyKey adds a link app over MCP, which starts without a notify
// key, and has app_notify_key issue one. It returns the app id and the key.
func addLinkWithNotifyKey(t *testing.T, cs *mcp.ClientSession) (string, string) {
	t.Helper()
	ctx := context.Background()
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
	return added.ID, kOut.NotifyKey
}

// notify sends one notification over MCP with dedupeKey and reads the answer.
func notify(t *testing.T, cs *mcp.ClientSession, appID, dedupeKey string) notifyAnswer {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "notify",
		Arguments: map[string]any{
			"app_id":     appID,
			"title":      "明日到期",
			"url":        "/?renew=1",
			"dedupe_key": dedupeKey,
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("notify err=%v res=%+v", err, res)
	}
	var n notifyAnswer
	if err := json.Unmarshal([]byte(text(t, res)), &n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMCPAppNotifyKeyAndDedupe(t *testing.T) {
	cs, fo := connectWithDevice(t)
	appID, key := addLinkWithNotifyKey(t, cs)

	// The first send is delivered. The second with the same dedupe_key is
	// answered as a duplicate of the first and reaches no device.
	n1 := notify(t, cs, appID, "jjz-d1")
	if n1.Deduplicated || n1.NoOutlet || n1.ID == 0 {
		t.Fatalf("notify 1 = %+v, want it delivered", n1)
	}
	n2 := notify(t, cs, appID, "jjz-d1")
	if !n2.Deduplicated || n2.ID != n1.ID {
		t.Fatalf("notify 2 = %+v, want Deduplicated=true ID=%d", n2, n1.ID)
	}
	if len(fo.sent) != 1 {
		t.Fatalf("the outlet got %d pushes, want 1: a duplicate is not sent again", len(fo.sent))
	}
	// Another key is another notification.
	if n3 := notify(t, cs, appID, "jjz-d0"); n3.Deduplicated || n3.ID == n1.ID || len(fo.sent) != 2 {
		t.Fatalf("notify with another key = %+v, pushes = %d; want a second delivery", n3, len(fo.sent))
	}
	if key == "" {
		t.Fatal("app_notify_key returned no key")
	}
}

// Without an outlet a notification is only recorded, and a record holds no
// dedupe key: the same key is recorded again rather than refused.
func TestMCPNotifyWithoutOutletDoesNotDedupe(t *testing.T) {
	cs, _ := connectV1(t)
	appID, _ := addLinkWithNotifyKey(t, cs)

	n1 := notify(t, cs, appID, "jjz-d1")
	n2 := notify(t, cs, appID, "jjz-d1")
	if !n1.NoOutlet || !n2.NoOutlet || n1.Deduplicated || n2.Deduplicated || n1.ID == n2.ID {
		t.Fatalf("without an outlet: first = %+v, second = %+v; want two records, neither a duplicate", n1, n2)
	}
}
