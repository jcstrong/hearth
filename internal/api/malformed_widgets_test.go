package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

// TestMalformedWidgetWritesAreRefused: a widget declaration broken in any of
// the ways a hand or an agent can break one — an empty size, a name over the
// limit or with an illegal character, sizes that are not a list — is refused
// where it enters, with the reason, and the app is as it was. None of it
// reaches the home screen, so there is nothing there to degrade.
func TestMalformedWidgetWritesAreRefused(t *testing.T) {
	env := newV1Env(t)
	app, err := env.svc.Apps.AddLink(context.Background(), service.ActorUser, service.NewLinkApp{
		Name: "Photos", URL: "http://192.168.1.10:2283/",
	})
	if err != nil {
		t.Fatal(err)
	}
	id, base := app.ID, env.srv.URL
	at := "/api/apps/" + id
	whole := `{"source":"page","sizes":["m"],"refresh":600,"html":"<!doctype html><html><body><p>Photos today</p></body></html>"}`
	if code, body := do(t, http.MethodPut, base+at+"/widgets/today", whole); code != 200 {
		t.Fatalf("the whole widget: %d %s", code, body)
	}
	_, before := get(t, base+"/api/ui/apps")

	long := strings.Repeat("a", 33)
	cases := []struct {
		what, path, body, reason string
	}{
		{"a name over the limit", at + "/widgets/" + long, whole, "must match"},
		{"a name with an illegal character", at + "/widgets/today!", whole, "must match"},
		{"a name with a space", at + "/widgets/" + url.PathEscape("Bad Name"), whole, "must match"},
		{"a name that does not start right", at + "/widgets/-today", whole, "must match"},
		{"an empty size: an empty segment", at + "/widgets/today", `{"source":"embed","sizes":["m",""],"embed":{"url":"http://192.168.1.10:8080/"}}`, "only s, m, l, xl are allowed"},
		{"a size that is no size", at + "/widgets/today", `{"source":"embed","sizes":["2x"],"embed":{"url":"http://192.168.1.10:8080/"}}`, "only s, m, l, xl are allowed"},
		{"a size twice", at + "/widgets/today", `{"source":"embed","sizes":["m","m"],"embed":{"url":"http://192.168.1.10:8080/"}}`, "twice"},
		{"no sizes where none may be missing", at + "/widgets/today", `{"source":"template","sizes":[],"template":{"kind":"metric"}}`, "declares no sizes"},
		{"a refresh out of range", at + "/widgets/today", `{"source":"page","sizes":["m"],"refresh":5}`, "0 or 60"},
		{"sizes that are not a list, the flag syntax", at + "/widgets/today", `{"source":"page","sizes":"m,l"}`, "not valid JSON"},
		{"a name that is not text", at + "/widgets/today", `{"name":7,"source":"page","sizes":["m"]}`, "not valid JSON"},
		{"a refresh that is not a number", at + "/widgets/today", `{"source":"page","sizes":["m"],"refresh":"600"}`, "not valid JSON"},
		{"a source Hearth does not know", at + "/widgets/today", `{"source":"iframe","sizes":["m"]}`, "unknown widget source"},
		{"a body that is not JSON", at + "/widgets/today", `{"source":"page","sizes":[`, "not valid JSON"},
		{"the whole list with a broken declaration in it", at + "/meta", `{"widgets":[{"name":"today","source":"page","sizes":["m"],"page":{"hosting":"hearth","version":1}},{"name":"Bad Name","source":"page","sizes":["m"],"page":{"hosting":"hearth","version":1}}]}`, "must match"},
		{"the whole list where the sizes are not a list", at + "/meta", `{"widgets":[{"name":"today","sizes":"m"}]}`, "not valid JSON"},
	}
	for _, c := range cases {
		code, body := do(t, http.MethodPut, base+c.path, c.body)
		if code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400: %s", c.what, code, body)
			continue
		}
		var e struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(body, &e); err != nil || e.Code == "" || !strings.Contains(e.Message, c.reason) {
			t.Errorf("%s: answer = %s, want an error whose message says %q", c.what, body, c.reason)
		}
	}

	// The app is as it was: one whole declaration, served where it was.
	_, after := get(t, base+"/api/ui/apps")
	if string(after) != string(before) {
		t.Errorf("the app changed under refused writes:\n before %s\n after  %s", before, after)
	}
	if code, body := get(t, base+"/w/"+id+"/today"); code != 200 || !strings.Contains(string(body), "Photos today") {
		t.Errorf("GET /w/%s/today: %d %s", id, code, body)
	}
}

// TestARowNobodyWroteThroughHearthIsCleanedOnTheWayOut: a row that holds
// what no write would have let in is read as the declarations in it that are
// whole, and nothing else — the home screen never sees the broken ones.
func TestARowNobodyWroteThroughHearthIsCleanedOnTheWayOut(t *testing.T) {
	env := newV1Env(t)
	ctx := context.Background()
	for _, row := range []struct{ id, widgets string }{
		{"odd", `[42,{"name":"Bad Name","sizes":["m"]},{"name":"preview","source":"page","sizes":null,"refresh":300},{"name":"today","sizes":["m","2x"]},{"name":"kept","sizes":["s"],"refresh":60}]`},
		{"worse", `not json at all`},
		{"empty", ``},
	} {
		if err := env.st.InsertApp(ctx, store.App{
			ID: row.id, HostID: "local", Name: row.id, Kind: "link", Source: "cli", Status: "active", Widgets: row.widgets,
		}); err != nil {
			t.Fatal(err)
		}
	}
	base := env.srv.URL
	_, body := get(t, base+"/api/ui/apps")
	if strings.Contains(string(body), `"sizes":null`) || strings.Contains(string(body), "Bad Name") || strings.Contains(string(body), `"2x"`) {
		t.Fatalf("a broken declaration reaches the home screen: %s", body)
	}
	var apps []service.HomeApp
	if err := json.Unmarshal(body, &apps); err != nil {
		t.Fatalf("apps = %s (%v)", body, err)
	}
	seen := map[string][]string{}
	for _, a := range apps {
		for _, w := range a.Widgets {
			seen[a.ID] = append(seen[a.ID], w.Name)
			if w.Sizes == nil {
				t.Errorf("%s/%s: sizes are nil on the wire", a.ID, w.Name)
			}
		}
	}
	if got := strings.Join(seen["odd"], ","); got != "kept" {
		t.Errorf("odd's declarations on the wire = %q, want only kept", got)
	}
	for _, id := range []string{"worse", "empty"} {
		if len(seen[id]) != 0 {
			t.Errorf("%s's declarations on the wire = %q, want none", id, seen[id])
		}
	}
	// The app page's context reads the same row the same way.
	_, body = get(t, base+"/api/apps/odd/context")
	if !strings.Contains(string(body), `"widgets":[{"name":"kept"`) || strings.Contains(string(body), "Bad Name") {
		t.Errorf("context of odd = %s, want only kept", body)
	}
}
