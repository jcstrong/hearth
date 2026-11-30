package service

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/uikit"
)

// What parseWidgets promises for any text a row may hold: it does not
// panic, the result is never nil, every declaration in it is whole, and
// whatever is not whole is dropped with a warning while the rest stand.

// loggedWarnings runs fn with the package logger writing into a buffer, and
// returns what it wrote.
func loggedWarnings(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(before)
	fn()
	return buf.String()
}

const WHOLE = `{"name":"today","source":"page","sizes":["m","l"],"refresh":600}`
const PREVIEW_PAGE_JSON = `{"name":"preview","source":"page","sizes":[],"refresh":300,"page":{"hosting":"hearth","version":2,"entry":"index.html"}}`

func TestParseWidgetsDropsWhatIsNotWholeAndKeepsTheRest(t *testing.T) {
	// Each way a declaration can be broken.
	broken := []struct{ why, json string }{
		{"not an object", `42`},
		{"null", `null`},
		{"a string", `"today"`},
		{"a nested list", `[{"name":"today"}]`},
		{"no name", `{"sizes":["m"],"refresh":0}`},
		{"an empty name", `{"name":"","sizes":["m"],"refresh":0}`},
		{"a name that is not text", `{"name":7,"sizes":["m"],"refresh":0}`},
		{"a name with a space", `{"name":"Bad Name","sizes":["m"],"refresh":0}`},
		{"a name with an illegal character", `{"name":"tomorrow!","sizes":["m"],"refresh":0}`},
		{"a name over the limit (33 characters)", `{"name":"abcdefghijklmnopqrstuvwxyz0123456","sizes":["m"],"refresh":0}`},
		{"a name that does not start right", `{"name":"-today","sizes":["m"],"refresh":0}`},
		{"sizes as text, the flag syntax", `{"name":"today","sizes":"m,l","refresh":0}`},
		{"a size that is no size", `{"name":"today","sizes":["m","2x"],"refresh":0}`},
		{"an empty size: an empty segment", `{"name":"today","sizes":["m",""],"refresh":0}`},
		{"a size that is not text", `{"name":"today","sizes":[1],"refresh":0}`},
		{"a size twice", `{"name":"today","sizes":["m","m"],"refresh":0}`},
		{"refresh as text", `{"name":"today","sizes":["m"],"refresh":"600"}`},
		{"no sizes where only a hosted page may have none", `{"name":"today","source":"template","sizes":[],"refresh":0,"template":{"kind":"metric"}}`},
		{"no sizes at all on an embed", `{"name":"today","source":"embed","refresh":0,"embed":{"url":"http://192.168.1.10:8080/"}}`},
		{"a source Hearth does not know", `{"name":"today","source":"iframe","sizes":["m"],"refresh":0}`},
		{"an embed without its address", `{"name":"today","source":"embed","sizes":["m"],"refresh":0}`},
		{"an embed with a blank address", `{"name":"today","source":"embed","sizes":["m"],"refresh":0,"embed":{"url":"  "}}`},
		{"a template without its kind", `{"name":"today","source":"template","sizes":["m"],"refresh":0}`},
		{"a template of a kind there is not", `{"name":"today","source":"template","sizes":["m"],"refresh":0,"template":{"kind":"table"}}`},
		{"a page hosted who knows how", `{"name":"today","source":"page","sizes":["m"],"refresh":0,"page":{"hosting":"elsewhere"}}`},
	}
	// Whole ones, of every kind, to stand between the broken ones.
	whole := []string{
		WHOLE,
		PREVIEW_PAGE_JSON,
		`{"name":"region-m","source":"embed","sizes":["m"],"refresh":21600,"embed":{"url":"http://192.168.1.10:8080/","crops":{"m":{"ref_width":390,"ref_height":844,"x":20,"y":300,"w":350,"h":139.5}}}}`,
		`{"name":"state","source":"template","sizes":["s"],"refresh":0,"template":{"kind":"status","data_url":"http://192.168.1.10:8080/api/state"}}`,
		`{"name":"old","sizes":["s"],"refresh":600}`,
	}
	elems := make([]string, 0, 2*len(broken))
	for i := range broken {
		elems = append(elems, broken[i].json, whole[i%len(whole)])
	}
	raw := "[" + strings.Join(elems, ",") + "]"

	var got []WidgetDecl
	logged := loggedWarnings(t, func() { got = parseWidgets(raw) })
	if len(got) != len(broken) {
		t.Fatalf("%d declarations kept of %d, want the %d whole ones: %+v", len(got), len(elems), len(broken), got)
	}
	// The whole ones come out in their order, each exactly as it went in.
	for i, w := range got {
		var want WidgetDecl
		if err := json.Unmarshal([]byte(whole[i%len(whole)]), &want); err != nil {
			t.Fatal(err)
		}
		want = withSizedWidgets([]WidgetDecl{want})[0]
		if !reflect.DeepEqual(w, want) {
			t.Errorf("kept[%d] = %+v, want %+v", i, w, want)
		}
	}
	if n := strings.Count(logged, "dropping it"); n != len(broken) {
		t.Errorf("%d warnings of a dropped declaration, want %d:\n%s", n, len(broken), logged)
	}
	// Each broken one alone is dropped alone, and beside a whole one that one stands.
	for _, b := range broken {
		if got := parseWidgets("[" + b.json + "]"); len(got) != 0 {
			t.Errorf("%s: kept %+v", b.why, got)
		}
		if got := parseWidgets("[" + b.json + "," + WHOLE + "]"); len(got) != 1 || got[0].Name != "today" {
			t.Errorf("%s: beside a whole one = %+v, want only today", b.why, got)
		}
	}
	// A list that is not a list says so once, and is empty.
	logged = loggedWarnings(t, func() {
		if got := parseWidgets(`{"name":"today"}`); len(got) != 0 {
			t.Errorf("parseWidgets of an object = %+v, want none", got)
		}
	})
	if strings.Count(logged, "corrupted") != 1 {
		t.Errorf("a list that does not decode is not reported once:\n%s", logged)
	}
}

func TestParseWidgetsNeverPanicsAndAlwaysEndsTheSameWay(t *testing.T) {
	// What a row may hold: nothing, broken JSON, JSON of another shape, text.
	for _, raw := range []string{
		"", " ", "null", "[]", "{}", "[", "nul", "[[[[[", "[1,2,3]", "[null]", `[""]`, "[\"']",
		"[" + strings.Repeat(`{"name":"a","sizes":["m"]},`, 500) + `{"name":"a","sizes":["m"]}]`,
		`[{"name":"` + strings.Repeat("长", 5000) + `","sizes":["m"]}]`,
		"\x00\xff\xfe", strings.Repeat("\x00", 64), "\"today:m,l:600\"",
		`{"widgets":[{"name":"today","sizes":["m"]}]}`,
		`[{"name":"a","sizes":["m"],"embed":{"crops":{"m":null}}}]`,
	} {
		out := parseWidgets(raw)
		if out == nil {
			t.Errorf("parseWidgets(%q) = nil, want a list", raw)
			continue
		}
		for _, w := range out {
			if _, ok := cleanWidget(w); !ok {
				t.Errorf("parseWidgets(%q) kept %+v, which is not whole", raw, w)
			}
		}
		// Reading what it gives again changes nothing: the shape is fixed.
		again, err := json.Marshal(out)
		if err != nil {
			t.Fatalf("marshal %+v: %v", out, err)
		}
		if twice := parseWidgets(string(again)); !reflect.DeepEqual(twice, out) {
			t.Errorf("parseWidgets(%q) is not fixed: %s reads back as %+v, not %+v", raw, again, twice, out)
		}
		if strings.Contains(string(again), ":null") {
			t.Errorf("parseWidgets(%q) puts a null on the wire: %s", raw, again)
		}
	}
}

func TestWidgetsRoundTripThroughTheStoredJSON(t *testing.T) {
	ws := []WidgetDecl{
		{Name: "summary", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeM, uikit.SizeL}, Refresh: 0, Page: &WidgetPage{Hosting: WidgetHostingApp}},
		{Name: "overview", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeS, uikit.SizeM, uikit.SizeL, uikit.SizeXL}, Refresh: 0, Page: &WidgetPage{Hosting: WidgetHostingBuiltin}},
		{Name: "region-m", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM}, Refresh: 21600,
			Embed: &WidgetEmbed{URL: "http://192.168.1.10:8080/", Crops: map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 844, X: 20, Y: 300, W: 350, H: 139.5}}}},
		{Name: "preview", Source: WidgetSourcePage, Sizes: []uikit.Size{}, Refresh: 300, Page: &WidgetPage{Hosting: WidgetHostingHearth, Version: 2, Entry: "index.html"}},
		{Name: "old", Sizes: []uikit.Size{uikit.SizeS}, Refresh: 600},
	}
	raw, err := json.Marshal(ws)
	if err != nil {
		t.Fatal(err)
	}
	if back := parseWidgets(string(raw)); !reflect.DeepEqual(back, ws) {
		t.Errorf("round trip changed the declarations:\n in  %s\n out %+v", raw, back)
	}
	if !strings.Contains(string(raw), `"sizes":[]`) || strings.Contains(string(raw), "null") {
		t.Errorf("the stored form has a null or lost the empty list: %s", raw)
	}
	// The nil slice of a request reads back as the empty list of a write.
	req := []WidgetDecl{{Name: "preview", Source: WidgetSourcePage, Refresh: 300, Page: &WidgetPage{Hosting: WidgetHostingHearth, Version: 1}}}
	fromNil, _ := json.Marshal(req)
	if got := parseWidgets(string(fromNil)); len(got) != 1 || got[0].Sizes == nil || len(got[0].Sizes) != 0 {
		t.Errorf("a declaration stored with sizes null reads as %+v, want an empty list", got)
	}
}

// FuzzParseWidgets: for any text, parseWidgets does not panic, gives a list
// of whole declarations, and reading its own output back gives the same.
func FuzzParseWidgets(f *testing.F) {
	for _, seed := range []string{
		"", "[]", `[{"name":"today","sizes":["m","l"],"refresh":600}]`, PREVIEW_PAGE_JSON, WHOLE,
		`[42,{"name":"Bad Name","sizes":["m"]},{"name":"today","sizes":["m","2x"]}]`,
		`{"name":"today"}`, "[", "null", `[{"name":"a","sizes":["m"],"embed":{"url":"x"}}]`,
		`[{"name":"` + strings.Repeat("a", 40) + `","sizes":["m"]}]`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		out := parseWidgets(raw)
		if out == nil {
			t.Fatalf("parseWidgets(%q) = nil", raw)
		}
		for _, w := range out {
			if _, ok := cleanWidget(w); !ok {
				t.Fatalf("parseWidgets(%q) kept %+v, which is not whole", raw, w)
			}
		}
		again, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		if twice := parseWidgets(string(again)); !reflect.DeepEqual(twice, out) {
			t.Fatalf("parseWidgets(%q) is not fixed: %s reads back as %+v, not %+v", raw, again, twice, out)
		}
	})
}
