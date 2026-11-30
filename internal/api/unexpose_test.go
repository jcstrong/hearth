package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

// DELETE /api/apps/{id}/expose takes an app off the tailnet: Hearth's entry
// goes, the app forgets its address, and it can be asked for one again.
func TestUnexposeRouteTakesAnAppOffTheTailnet(t *testing.T) {
	env := newV1Env(t)
	base := env.srv.URL
	res, err := env.svc.Apps.Publish(t.Context(), service.PublishRequest{Name: "Demo", ID: "demo", Port: 5199})
	if err != nil {
		t.Fatal(err)
	}
	if res.App.RemoteURL == "" {
		t.Fatalf("the app was not put on the tailnet to begin with: %+v", res.App)
	}
	code, body := do(t, http.MethodDelete, base+"/api/apps/demo/expose", "")
	var app service.HomeApp
	if code != 200 || json.Unmarshal(body, &app) != nil || app.ID != "demo" || app.RemoteURL != "" {
		t.Fatalf("DELETE expose: %d %s", code, body)
	}
	// The page says it is off the tailnet and left out, and nothing of it is served.
	code, body = get(t, base+"/api/network")
	var net service.NetworkState
	if code != 200 || json.Unmarshal(body, &net) != nil || len(net.Apps) != 1 || net.Apps[0].Remote.State != service.RemoteNoExpose || net.Serve == nil || net.Serve.Managed != 0 {
		t.Fatalf("network after: %d %s", code, body)
	}
	if a, _ := env.svc.Apps.Get(t.Context(), "demo"); a.RemoteURL != "" || !a.NoExpose || a.Port != 5199 {
		t.Errorf("stored after: %+v, want no tailnet address, left out, its port kept", a)
	}

	// Nothing left to take away, and no such app.
	for _, tc := range []struct{ id, code string }{{"demo", "not_exposed"}, {"nope", "app_not_found"}} {
		if code, body = do(t, http.MethodDelete, base+"/api/apps/"+tc.id+"/expose", ""); code != 404 || !bytes.Contains(body, []byte(`"`+tc.code+`"`)) {
			t.Errorf("DELETE expose %s: %d %s, want 404 %s", tc.id, code, body, tc.code)
		}
	}

	// Asked for again, it is back where it was.
	if code, body = post(t, base+"/api/apps/demo/expose"); code != 200 || json.Unmarshal(body, &app) != nil || app.RemoteURL != res.App.RemoteURL {
		t.Fatalf("POST expose again: %d %s", code, body)
	}
	if a, _ := env.svc.Apps.Get(t.Context(), "demo"); a.RemoteURL == "" || a.NoExpose {
		t.Errorf("stored after exposing again: %+v", a)
	}
	if code, body = do(t, http.MethodDelete, base+"/api/apps/demo/expose", ""); code != 200 {
		t.Errorf("DELETE expose again: %d %s", code, body)
	}
}
