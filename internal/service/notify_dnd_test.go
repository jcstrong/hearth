package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/herr"
)

func window(start, end string) DNDWindow { return DNDWindow{Start: start, End: end} }

// The quiet-hours judgement holds for every window, the ones past midnight
// included, and for windows that overlap.
func TestQuietHoursKeepSeveralWindows(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	ws := []DNDWindow{window("00:30", "07:30"), window("12:00", "13:00"), window("23:00", "06:00")}
	if _, err := e.svc.Notify.SetDND(ctx, DND{Enabled: true, Windows: ws}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		h, m  int
		quiet bool
	}{
		{0, 29, true}, {7, 29, true}, {7, 30, false}, {11, 59, false}, {12, 0, true}, {12, 59, true}, {13, 0, false},
		{22, 59, false}, {23, 0, true},
	} {
		*e.now = at(tc.h, tc.m)
		res, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x", Level: "critical"})
		if err != nil {
			t.Fatal(err)
		}
		want := "critical"
		if tc.quiet {
			want = "passive"
		}
		if res.DNDApplied != tc.quiet || res.Level != want || e.fo.last().Msg.Level != want {
			t.Errorf("%02d:%02d: dnd_applied = %v, level = %s, want quiet %v and %s", tc.h, tc.m, res.DNDApplied, res.Level, tc.quiet, want)
		}
	}
	// Read back as they were given.
	if d, err := e.svc.Notify.GetDND(ctx); err != nil || !d.Enabled || !reflect.DeepEqual(d.Windows, ws) {
		t.Fatalf("quiet hours read back = %+v (%v), want %+v", d, err, ws)
	}
}

func TestDNDWindowsAreValidated(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	thirteen := make([]DNDWindow, 13)
	for i := range thirteen {
		thirteen[i] = window(fmt.Sprintf("%02d:00", i), "23:00")
	}
	refused := []struct {
		name    string
		ws      []DNDWindow
		problem string
		fixHint string
	}{
		{"no window at all", nil, "at least one window", ""},
		{"a time that is not HH:MM", []DNDWindow{window("07:30", "25:00")}, `"25:00"`, "24-hour HH:MM"},
		{"two that are exactly the same", []DNDWindow{window("23:00", "06:00"), window("09:00", "10:00"), window("23:00", "06:00")}, "window 1 and window 3 are exactly the same", "overlapping windows are fine"},
		{"the same two, spelled another way", []DNDWindow{window("7:30", "07:30"), window("07:30", "7:30")}, "exactly the same", ""},
		{"thirteen", thirteen, "at most 12 windows", ""},
	}
	for _, tc := range refused {
		_, err := e.svc.Notify.SetDND(ctx, DND{Enabled: true, Windows: tc.ws})
		he := herrOf(err)
		if he == nil || he.Code != "invalid_argument" || !strings.Contains(he.Message, tc.problem) {
			t.Errorf("%s: err = %v, want invalid_argument saying %q", tc.name, err, tc.problem)
			continue
		}
		if tc.fixHint != "" && !strings.Contains(he.FixHint, tc.fixHint) {
			t.Errorf("%s: fix hint = %q, want it to say %q", tc.name, he.FixHint, tc.fixHint)
		}
	}
	// A refused list changes nothing.
	if d, _ := e.svc.Notify.GetDND(ctx); !reflect.DeepEqual(d.Windows, []DNDWindow{window("00:30", "07:30")}) {
		t.Fatalf("a refused list was stored: %+v", d.Windows)
	}
	// Overlapping ones are fine, so is one that never applies, and the times
	// are stored in one spelling.
	d, err := e.svc.Notify.SetDND(ctx, DND{Enabled: true, Windows: []DNDWindow{window("23:00", "06:00"), window("5:00", "8:00"), window("09:00", "09:00")}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []DNDWindow{window("23:00", "06:00"), window("05:00", "08:00"), window("09:00", "09:00")}; !reflect.DeepEqual(d.Windows, want) {
		t.Fatalf("stored = %+v, want %+v", d.Windows, want)
	}
	*e.now = at(9, 30)
	if res, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x", Level: "critical"}); err != nil || res.DNDApplied {
		t.Errorf("a window whose start and end are the time applied: %+v %v", res, err)
	}
}

// The body of PUT /api/notify/dnd is the list of windows; the single window
// of an earlier shape is still read, as one window.
func TestDNDUpdateReadsTheListAndTheOlderSingleWindow(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	on, off := true, false
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	two := []DNDWindow{window("00:30", "07:30"), window("23:00", "06:00")}
	for _, tc := range []struct {
		name string
		in   DNDUpdate
		want DND
		code string
	}{
		{"the list", DNDUpdate{Enabled: &on, Windows: raw(`[{"start":"00:30","end":"07:30"},{"start":"23:00","end":"06:00"}]`)},
			DND{Enabled: true, Windows: two}, ""},
		{"the older single window", DNDUpdate{Enabled: &off, Start: "22:00", End: "06:00"},
			DND{Enabled: false, Windows: []DNDWindow{window("22:00", "06:00")}}, ""},
		{"nothing", DNDUpdate{}, DND{}, "invalid_argument"},
		{"no enabled", DNDUpdate{Windows: raw(`[{"start":"00:30","end":"07:30"}]`)}, DND{}, "invalid_argument"},
		{"no windows", DNDUpdate{Enabled: &on}, DND{}, "invalid_argument"},
		{"a null list", DNDUpdate{Enabled: &on, Windows: raw(`null`)}, DND{}, "invalid_argument"},
		{"not a list", DNDUpdate{Enabled: &on, Windows: raw(`{"start":"00:30","end":"07:30"}`)}, DND{}, "invalid_argument"},
		{"both spellings", DNDUpdate{Enabled: &on, Windows: raw(`[{"start":"00:30","end":"07:30"}]`), Start: "01:00", End: "02:00"}, DND{}, "invalid_argument"},
	} {
		got, err := tc.in.Dnd()
		if tc.code != "" {
			if he := herrOf(err); he == nil || he.Code != tc.code || he.FixHint == "" {
				t.Errorf("%s: err = %v, want %s with a fix hint", tc.name, err, tc.code)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v (%v), want %+v", tc.name, got, err, tc.want)
		}
	}
	// An empty list is read for what it is and refused when it is stored:
	// quiet hours are switched off, not emptied.
	got, err := (DNDUpdate{Enabled: &on, Windows: raw(`[]`)}).Dnd()
	if err != nil || !got.Enabled || len(got.Windows) != 0 {
		t.Errorf("an empty list read = %+v (%v)", got, err)
	} else if _, err := e.svc.Notify.SetDND(ctx, got); code(err) != "invalid_argument" {
		t.Errorf("storing an empty list: err = %v, want invalid_argument", err)
	}
	// What the settings page sends decodes into the same thing.
	var u DNDUpdate
	if err := json.Unmarshal([]byte(`{"enabled":true,"windows":[{"start":"00:30","end":"07:30"}]}`), &u); err != nil {
		t.Fatal(err)
	}
	if got, err := u.Dnd(); err != nil || !reflect.DeepEqual(got, DND{Enabled: true, Windows: []DNDWindow{window("00:30", "07:30")}}) {
		t.Errorf("decoded body = %+v (%v)", got, err)
	}
}

// Every window gets its own summary once it has ended; until then the count
// of what was silenced grows with each one.
func TestEveryWindowGetsItsOwnSummary(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	if _, err := e.svc.Notify.SetDND(ctx, DND{Enabled: true, Windows: []DNDWindow{window("00:30", "07:30"), window("12:00", "13:00")}}); err != nil {
		t.Fatal(err)
	}
	send := func(title string) {
		t.Helper()
		if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: title}); err != nil {
			t.Fatal(err)
		}
	}
	silenced := func() int {
		t.Helper()
		d, err := e.svc.Notify.GetDND(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return d.Silenced
	}
	*e.now = at(3, 0)
	send("night one")
	send("night two")
	if got := silenced(); got != 2 {
		t.Fatalf("silenced at night = %d, want 2", got)
	}
	// Between the windows the first summary goes out and the count starts over.
	*e.now = at(8, 0)
	if sent, err := e.svc.Notify.RunDigest(ctx); err != nil || !sent {
		t.Fatalf("summary after the night window: sent = %v, err = %v", sent, err)
	}
	if m := e.fo.last().Msg; !strings.Contains(m.Title, "2") {
		t.Errorf("summary = %+v, want it to count the two of the night", m)
	}
	if got := silenced(); got != 0 {
		t.Fatalf("silenced after the summary = %d, want 0", got)
	}
	*e.now = at(12, 30)
	send("noon")
	if got := silenced(); got != 1 {
		t.Fatalf("silenced at noon = %d, want 1", got)
	}
	if sent, _ := e.svc.Notify.RunDigest(ctx); sent {
		t.Fatal("a summary went out inside the noon window")
	}
	*e.now = at(13, 0)
	if sent, err := e.svc.Notify.RunDigest(ctx); err != nil || !sent {
		t.Fatalf("summary after the noon window: sent = %v, err = %v", sent, err)
	}
	if m := e.fo.last().Msg; !strings.Contains(m.Title, "有 1 条") {
		t.Errorf("summary = %+v, want it to count the one of noon", m)
	}
	if got := silenced(); got != 0 {
		t.Fatalf("silenced after the summary = %d, want 0", got)
	}
	if sent, _ := e.svc.Notify.RunDigest(ctx); sent {
		t.Fatal("the same notifications were summarised twice")
	}
}

// herrOf is err as a Hearth error; nil when it is none.
func herrOf(err error) *herr.Error {
	var he *herr.Error
	if errors.As(err, &he) {
		return he
	}
	return nil
}

// Quiet hours that cannot be read are said so, and saving them again is the
// way out.
func TestUnreadableQuietHoursAreSaidNotGuessed(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	if err := e.svc.Notify.d.Store.SetSetting(ctx, "dnd.windows", `[{"start":"00:30"`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Notify.GetDND(ctx); code(err) != "store_error" || !strings.Contains(err.Error(), "quiet hours") {
		t.Fatalf("err = %v, want store_error about the quiet hours", err)
	}
	if d, err := e.svc.Notify.SetDND(ctx, DND{Enabled: true, Windows: []DNDWindow{window("01:00", "02:00")}}); err != nil || !reflect.DeepEqual(d.Windows, []DNDWindow{window("01:00", "02:00")}) {
		t.Fatalf("saving again = %+v (%v)", d, err)
	}
}
