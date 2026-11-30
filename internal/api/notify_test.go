package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

func putDND(t *testing.T, base, body string) (int, []byte) {
	t.Helper()
	return do(t, http.MethodPut, base+"/api/notify/dnd", body)
}

// sendAs posts a notification with an app's key, the way an app does.
func sendAs(t *testing.T, base, key, body string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+"/api/notify", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, out
}

// GET /api/notify/dnd answers a list of windows; PUT takes the list back,
// refuses what cannot be stored, and still reads the single window an older
// client sends.
func TestDNDRouteKeepsSeveralWindows(t *testing.T) {
	env := newV1Env(t)
	base := env.srv.URL

	code, body := get(t, base+"/api/notify/dnd")
	var top map[string]json.RawMessage
	if code != 200 || json.Unmarshal(body, &top) != nil {
		t.Fatalf("GET dnd: %d %s", code, body)
	}
	for _, old := range []string{"start", "end"} {
		if _, still := top[old]; still {
			t.Errorf("the answer still carries %q: %s", old, body)
		}
	}
	var d service.DND
	if json.Unmarshal(body, &d) != nil || !d.Enabled || len(d.Windows) != 1 || d.Windows[0] != (service.DNDWindow{Start: "00:30", End: "07:30"}) || d.Silenced != 0 {
		t.Fatalf("default = %s", body)
	}

	two := `[{"start":"00:30","end":"07:30"},{"start":"23:00","end":"06:00"}]`
	if code, body = putDND(t, base, `{"enabled":true,"windows":`+two+`}`); code != 200 {
		t.Fatalf("PUT two windows: %d %s", code, body)
	}
	if json.Unmarshal(body, &d) != nil || len(d.Windows) != 2 || d.Windows[1] != (service.DNDWindow{Start: "23:00", End: "06:00"}) {
		t.Fatalf("PUT answer = %s", body)
	}
	if code, body = get(t, base+"/api/notify/dnd"); code != 200 || !bytes.Contains(body, []byte(`"windows":[{"start":"00:30","end":"07:30"},{"start":"23:00","end":"06:00"}]`)) {
		t.Fatalf("GET after PUT: %d %s", code, body)
	}

	thirteen := make([]string, 13)
	for i := range thirteen {
		thirteen[i] = `{"start":"` + string(rune('0'+i/10)) + string(rune('0'+i%10)) + `:00","end":"23:00"}`
	}
	for _, tc := range []struct{ name, body, code string }{
		{"two the same", `{"enabled":true,"windows":[{"start":"23:00","end":"06:00"},{"start":"23:00","end":"06:00"}]}`, "invalid_argument"},
		{"an empty list", `{"enabled":true,"windows":[]}`, "invalid_argument"},
		{"thirteen", `{"enabled":true,"windows":[` + strings.Join(thirteen, ",") + `]}`, "invalid_argument"},
		{"no windows", `{"enabled":true}`, "invalid_argument"},
		{"no enabled", `{"windows":` + two + `}`, "invalid_argument"},
		{"a time that is not HH:MM", `{"enabled":true,"windows":[{"start":"07:30","end":"25:00"}]}`, "invalid_argument"},
		{"both spellings", `{"enabled":true,"windows":` + two + `,"start":"01:00","end":"02:00"}`, "invalid_argument"},
		{"not an object", `[1,2]`, "invalid_argument"},
	} {
		code, body = putDND(t, base, tc.body)
		var e struct {
			Code    string `json:"code"`
			FixHint string `json:"fix_hint"`
		}
		if json.Unmarshal(body, &e) != nil || code != 400 || e.Code != tc.code || e.FixHint == "" {
			t.Errorf("%s: %d %s, want 400 %s with a fix hint", tc.name, code, body, tc.code)
		}
	}
	// A refused list changed nothing.
	if code, body = get(t, base+"/api/notify/dnd"); code != 200 || json.Unmarshal(body, &d) != nil || len(d.Windows) != 2 {
		t.Fatalf("GET after the refusals: %d %s", code, body)
	}
	// The single window of an earlier shape is read as a list of one.
	if code, body = putDND(t, base, `{"enabled":false,"start":"22:00","end":"06:00"}`); code != 200 {
		t.Fatalf("PUT the older shape: %d %s", code, body)
	}
	if json.Unmarshal(body, &d) != nil || d.Enabled || len(d.Windows) != 1 || d.Windows[0] != (service.DNDWindow{Start: "22:00", End: "06:00"}) {
		t.Fatalf("PUT the older shape answered %s", body)
	}
}

// silenced_count is what quiet hours lowered and the summary has not gone
// out for yet.
func TestDNDRouteCountsWhatQuietHoursSilenced(t *testing.T) {
	env := newV1Env(t)
	base := env.srv.URL
	ctx := t.Context()
	res, err := env.svc.Apps.Publish(ctx, service.PublishRequest{Name: "Demo", ID: "demo", Port: 5199})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.Notify.AddDevice(ctx, "phone", "PHONEKEY123456", ""); err != nil {
		t.Fatal(err)
	}
	// The clock of this environment stands at noon: a window around it applies.
	if code, body := putDND(t, base, `{"enabled":true,"windows":[{"start":"11:00","end":"13:00"}]}`); code != 200 {
		t.Fatalf("PUT dnd: %d %s", code, body)
	}
	for i := 0; i < 2; i++ {
		if code, body := sendAs(t, base, res.NotifyKey, `{"title":"x","level":"active"}`); code != 200 || !bytes.Contains(body, []byte(`"dnd_applied":true`)) {
			t.Fatalf("notification %d: %d %s", i+1, code, body)
		}
	}
	// One that was passive already is not the summary's to count.
	if code, body := sendAs(t, base, res.NotifyKey, `{"title":"x","level":"passive"}`); code != 200 || !bytes.Contains(body, []byte(`"dnd_applied":false`)) {
		t.Fatalf("passive notification: %d %s", code, body)
	}
	code, body := get(t, base+"/api/notify/dnd")
	var d service.DND
	if code != 200 || json.Unmarshal(body, &d) != nil || d.Silenced != 2 {
		t.Fatalf("GET dnd: %d %s, want silenced_count 2", code, body)
	}
	// The device list counts what was sent; the app says the same.
	code, body = get(t, base+"/api/notify/devices")
	var devs []service.DeviceInfo
	if code != 200 || json.Unmarshal(body, &devs) != nil || len(devs) != 1 || devs[0].Sent7d != 3 || devs[0].LastAt == 0 {
		t.Fatalf("GET devices: %d %s, want one device with three sent and a last moment", code, body)
	}
	code, body = get(t, base+"/api/ui/apps")
	if code != 200 || !bytes.Contains(body, []byte(`"notify_7d":3`)) || !bytes.Contains(body, []byte(`"notify_last_at":`)) {
		t.Fatalf("GET apps: %d %s, want notify_7d 3 and notify_last_at", code, body)
	}
}

// One Bark device is tested through its own route; the others are not asked.
func TestOneBarkDeviceIsTestedThroughItsOwnRoute(t *testing.T) {
	env := newV1Env(t)
	base := env.srv.URL
	env.out.failOn("bad")
	ctx := t.Context()
	for _, d := range []struct{ name, key string }{{"phone", "PHONEKEY123456"}, {"bad", "BROKENKEY654321"}} {
		if _, err := env.svc.Notify.AddDevice(ctx, d.name, d.key, ""); err != nil {
			t.Fatal(err)
		}
	}
	code, body := post(t, base+"/api/notify/devices/phone/test")
	if code != 200 || strings.TrimSpace(string(body)) != `[{"device":"phone","status":"ok","attempts":1}]` {
		t.Errorf("test phone: %d %s", code, body)
	}
	if code, body = post(t, base+"/api/notify/devices/bad/test"); code != 200 || !bytes.Contains(body, []byte(`"status":"failed"`)) || bytes.Contains(body, []byte("BROKENKEY")) {
		t.Errorf("test bad: %d %s", code, body)
	}
	if code, body = post(t, base+"/api/notify/devices/watch/test"); code != 404 || !bytes.Contains(body, []byte(`"not_found"`)) {
		t.Errorf("test a device there is not: %d %s", code, body)
	}
	// The route of every device still answers for every device, and a test
	// push counts as nothing sent.
	if code, body = post(t, base+"/api/notify/devices/test"); code != 200 || bytes.Count(body, []byte(`"device":`)) != 2 {
		t.Errorf("test all: %d %s", code, body)
	}
	if code, body = get(t, base+"/api/notify/devices"); code != 200 || bytes.Contains(body, []byte(`"sent_7d":1`)) {
		t.Errorf("devices after the test pushes: %d %s, want nothing counted", code, body)
	}
	// A test push is not in the history, so it is no failure of the outlet.
	code, body = get(t, base+"/api/notifications/recent")
	var recent service.RecentNotifications
	if code != 200 || json.Unmarshal(body, &recent) != nil || recent.Outlet.LastFailure != nil {
		t.Fatalf("recent after the test pushes: %d %s, want no failure on record", code, body)
	}

	// A notification that was not delivered is on record, with the way and
	// the device that failed; the device list counts what was sent.
	if _, err := env.svc.Apps.Publish(ctx, service.PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	if code, body = post(t, base+"/api/apps/demo/notify-test"); code != 200 {
		t.Fatalf("notify-test: %d %s", code, body)
	}
	code, body = get(t, base+"/api/notifications/recent")
	want := service.OutletFailure{Error: "bark: HTTP 500", Outlet: "bark", Device: "bad"}
	if code != 200 || json.Unmarshal(body, &recent) != nil || recent.Outlet.LastFailure == nil {
		t.Fatalf("recent: %d %s", code, body)
	} else if got := *recent.Outlet.LastFailure; got.Error != want.Error || got.Outlet != want.Outlet || got.Device != want.Device || got.At == 0 {
		t.Errorf("last failure = %+v, want %+v with its moment", got, want)
	}
	if code, body = get(t, base+"/api/notify/devices"); code != 200 ||
		!bytes.Contains(body, []byte(`"name":"phone","server":"https://api.day.app","key_hint":"PHON","sent_7d":1,"last_at":`)) ||
		!bytes.Contains(body, []byte(`"name":"bad","server":"https://api.day.app","key_hint":"BROK","sent_7d":0}`)) {
		t.Errorf("devices after a notification: %d %s", code, body)
	}
}
