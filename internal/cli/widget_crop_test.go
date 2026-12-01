package cli

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// framedWeather seeds a data directory the way a user leaves one: the link
// app Weather with a page region on m and l, framed on both sizes. Framing is
// done in Hearth's own pages, so the regions go in through the service, the
// way those pages send them.
func framedWeather(t *testing.T, dir string) {
	t.Helper()
	if _, err := run(t, "app", "add", "--name", "Weather", "--url", "https://box.tailnet-name.ts.net:8080/", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "app", "widget", "set", "weather", "region", "--source", "embed", "--sizes", "m,l",
		"--url", "https://box.tailnet-name.ts.net:8080/player/", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	// A one-shot CLI call without HEARTH_LISTEN still rejects embedding the port
	// `hearth serve` recorded in server.listen.
	{
		_, st, err := openServices(context.Background(), config.Config{DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.SetSetting(context.Background(), service.SettingServerListen, "[::]:17700"); err != nil {
			_ = st.Close()
			t.Fatal(err)
		}
		_ = st.Close()
		if _, err := run(t, "app", "widget", "set", "weather", "self", "--source", "embed", "--sizes", "s",
			"--url", "http://127.0.0.1:17700/apps/system/", "--data-dir", dir); errCode(err) != "embed_self_forbidden" {
			t.Fatalf("widget set against recorded server.listen port = %v, want embed_self_forbidden", err)
		}
	}
	svc, st, err := openServices(context.Background(), config.Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	for _, sz := range []uikit.Size{uikit.SizeM, uikit.SizeL} {
		if _, err := svc.UI.SetWidgetCrop(context.Background(), service.ActorUser, "weather", "region",
			service.WidgetCropRequest{Size: sz, Crop: &service.WidgetCrop{RefWidth: 390, RefHeight: 844, X: 20, Y: 300, W: 350, H: 139.5}},
			false); err != nil {
			t.Fatal(err)
		}
	}
}

// framedSizes reads, over a connection of its own, which sizes of the region
// have a region.
func framedSizes(t *testing.T, dir string) []string {
	t.Helper()
	svc, st, err := openServices(context.Background(), config.Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	ha, err := svc.UI.HomeApp(context.Background(), "weather")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range ha.Widgets {
		if w.Name != "region" || w.Embed == nil {
			continue
		}
		var out []string
		for _, sz := range []uikit.Size{uikit.SizeS, uikit.SizeM, uikit.SizeL, uikit.SizeXL} {
			if w.Embed.CropFor(sz) != nil {
				out = append(out, string(sz))
			}
		}
		return out
	}
	t.Fatal("the region is gone")
	return nil
}

// TestCLIMetaHasNoWidgetFlags: widgets are declared by "app widget" alone.
// "app meta" has lost --widget and --clear-widgets; "app publish --widget",
// which registers a page the app serves itself, stays.
func TestCLIMetaHasNoWidgetFlags(t *testing.T) {
	dir := t.TempDir()
	if _, err := run(t, "app", "add", "--name", "Weather", "--url", "https://box.tailnet-name.ts.net:8080/", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	// Both flags are gone, and the command stops on them as on any unknown flag.
	for _, flag := range []string{"--widget", "--clear-widgets"} {
		out, err := run(t, "app", "meta", "weather", flag, "--data-dir", dir)
		if err == nil || !strings.Contains(err.Error(), "unknown flag: "+flag) {
			t.Errorf("app meta %s = %q, err = %v; want an unknown-flag error", flag, out, err)
		}
	}
	out, err := run(t, "app", "meta", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"--widget", "--clear-widgets", "size pages"} {
		if strings.Contains(out, gone) {
			t.Errorf("app meta --help still mentions %q:\n%s", gone, out)
		}
	}
	for _, want := range []string{"--clear-integrations", "Widgets are not declared here", "app widget set / rm / clear-crop"} {
		if !strings.Contains(out, want) {
			t.Errorf("app meta --help lacks %q:\n%s", want, out)
		}
	}
	// Nothing was declared along the way.
	if out, err = run(t, "app", "context", "weather", "--json", "--data-dir", dir); err != nil || !strings.Contains(out, `"widgets": []`) {
		t.Fatalf("app context = %q, err = %v", out, err)
	}
	if out, err = run(t, "app", "publish", "--help"); err != nil || !strings.Contains(out, "--widget") {
		t.Errorf("app publish --help lost --widget: %v\n%s", err, out)
	}
}

// TestCLIWidgetClearCrop: an agent cannot frame a region but can take one
// away, one size at a time; it is a change like any other, a dry run says
// what it would do without doing it, and the rest of the declaration stays.
func TestCLIWidgetClearCrop(t *testing.T) {
	dir := t.TempDir()
	framedWeather(t, dir)
	clear := func(more ...string) (string, error) {
		t.Helper()
		return run(t, append([]string{"app", "widget", "clear-crop", "weather", "region", "--size", "m", "--data-dir", dir}, more...)...)
	}

	// --size says which one; without it the command stops.
	if _, err := run(t, "app", "widget", "clear-crop", "weather", "region", "--data-dir", dir); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("clear-crop without --size: err = %v, want a required-flag error", err)
	}

	// A dry run says what it would do and changes nothing.
	out, err := clear("--dry-run")
	if err != nil || out != "dry run: 清除 weather 的组件 region 在 M 上的框选\n" {
		t.Fatalf("dry run = %q, err = %v", out, err)
	}
	if got := framedSizes(t, dir); !slices.Equal(got, []string{"m", "l"}) {
		t.Fatalf("a dry run changed the stored regions: %v", got)
	}

	// The real one takes m's region away, under the agent's name, and leaves
	// the rest of the declaration as it was.
	out, err = clear("--agent", "helper", "--json")
	if err != nil {
		t.Fatalf("clear-crop: %v\n%s", err, out)
	}
	var res service.WriteResult[service.HomeApp]
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("json = %q (%v)", out, err)
	}
	if res.Status != service.StatusApplied || res.ChangeID == "" || len(res.Warnings) != 0 {
		t.Fatalf("result = %s %q %s", res.Status, res.Warnings, res.ChangeID)
	}
	e := res.Result.Widgets[0].Embed
	if e == nil || e.CropFor(uikit.SizeM) != nil || e.CropFor(uikit.SizeL) == nil ||
		e.URL != "https://box.tailnet-name.ts.net:8080/player/" || !slices.Equal(res.Result.Widgets[0].Sizes, []uikit.Size{uikit.SizeM, uikit.SizeL}) {
		t.Fatalf("region after the clear = %+v", res.Result.Widgets[0])
	}
	if got := framedSizes(t, dir); !slices.Equal(got, []string{"l"}) {
		t.Fatalf("stored regions = %v, want l alone", got)
	}
	out, err = run(t, "change", "list", "--limit", "1", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatalf("change list: %v\n%s", err, out)
	}
	var log struct {
		Changes []service.Change `json:"changes"`
	}
	if err := json.Unmarshal([]byte(out), &log); err != nil || len(log.Changes) != 1 {
		t.Fatalf("change list = %q (%v)", out, err)
	}
	if c := log.Changes[0]; c.ID != res.ChangeID || c.Actor != "agent:helper" || c.Summary != "清除 Weather 的组件 region 在 M 上的框选" {
		t.Fatalf("change = %+v", c)
	}
	// The app's context now names l alone as framed.
	if out, err = run(t, "app", "context", "weather", "--json", "--data-dir", dir); err != nil {
		t.Fatalf("context --json: %v\n%s", err, out)
	}
	var cx struct {
		App struct {
			Widgets []struct {
				Name  string `json:"name"`
				Embed *struct {
					Crops map[string]json.RawMessage `json:"crops"`
				} `json:"embed"`
			} `json:"widgets"`
		} `json:"app"`
	}
	if err := json.Unmarshal([]byte(out), &cx); err != nil {
		t.Fatalf("context = %s (%v)", out, err)
	}
	var crops map[string]json.RawMessage
	for _, w := range cx.App.Widgets {
		if w.Name == "region" && w.Embed != nil {
			crops = w.Embed.Crops
		}
	}
	if len(crops) != 1 || crops["l"] == nil || crops["m"] != nil {
		t.Fatalf("crops = %v", crops)
	}

	// A size that has no region: nothing changes, and the line says so.
	if out, err = clear(); err != nil || out != "applied\nwarning: 没有变化，未记录变更\n" {
		t.Fatalf("clearing again = %q, err = %v", out, err)
	}

	// Like any change it can be undone, and m's region is back.
	if out, err = run(t, "change", "revert", res.ChangeID, "--data-dir", dir); err != nil || !strings.HasPrefix(out, "applied") {
		t.Fatalf("revert = %q, err = %v", out, err)
	}
	if got := framedSizes(t, dir); !slices.Equal(got, []string{"m", "l"}) {
		t.Fatalf("regions after the revert = %v", got)
	}

	// What is refused, each with its code and a way out.
	if _, err := run(t, "app", "widget", "set", "weather", "now", "--source", "template", "--template-kind", "metric",
		"--sizes", "s", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		code string
		hint string
	}{
		{"a size the region does not cover", []string{"weather", "region", "--size", "xl"}, "invalid_size", "add size xl to the widget first, or frame one of: m, l"},
		{"not a size", []string{"weather", "region", "--size", "big"}, "invalid_size", "use one of s, m, l, xl"},
		{"a template has no region", []string{"weather", "now", "--size", "s"}, "invalid_widget", ""},
		{"no such widget", []string{"weather", "gone", "--size", "m"}, "widget_not_found", ""},
		{"no such app", []string{"nas", "region", "--size", "m"}, "app_not_found", ""},
	} {
		args := append([]string{"app", "widget", "clear-crop"}, tc.args...)
		out, err := run(t, append(args, "--data-dir", dir)...)
		he := herr.From(err)
		if err == nil || he.Code != tc.code || (tc.hint != "" && he.FixHint != tc.hint) {
			t.Errorf("%s: code = %q, hint = %q, err = %v, out = %q; want %q / %q", tc.name, he.Code, he.FixHint, err, out, tc.code, tc.hint)
		}
	}

	// The help says what it is for.
	if out, err = run(t, "app", "widget", "clear-crop", "--help"); err != nil || !strings.Contains(out, "Agents cannot frame a region") {
		t.Errorf("clear-crop --help = %q, err = %v", out, err)
	}
	if out, err = run(t, "app", "widget", "--help"); err != nil || !strings.Contains(out, "clear-crop") {
		t.Errorf("app widget --help = %q, err = %v", out, err)
	}
}

// TestCLIWidgetSetHelp: the help of "app widget set" says who frames a
// region, that a call replaces the whole declaration, where to take one away
// and that a hosted page is checked.
func TestCLIWidgetSetHelp(t *testing.T) {
	out, err := run(t, "app", "widget", "set", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "crop region in preview") {
		t.Errorf("app widget set --help still speaks of a cropping preview:\n%s", out)
	}
	for _, want := range []string{
		"A call replaces the whole declaration", "the user frames the region in Hearth",
		"hearth app widget clear-crop <app_id> <name> --size <s>", "lint <code> @ <file>:<line>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("app widget set --help lacks %q:\n%s", want, out)
		}
	}
}
