package service

import (
	"bytes"
	"embed"
	"flag"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/widgetproxy"
)

//go:embed testdata/template/*.json
var templateSamples embed.FS

// updateGolden rewrites the golden pages; without it the tests only compare.
var updateGolden = flag.Bool("update", false, "rewrite the golden pages under testdata/template/golden")

// goldenNow is the moment every golden page is rendered at; its data was
// fetched five minutes earlier.
var goldenNow = time.Date(2026, 11, 26, 9, 0, 0, 0, time.FixedZone("CST", 8*3600))

var goldenTitles = map[string]string{TemplateMetric: "Weather", TemplateList: "NAS 动态", TemplateStatus: "NAS 状态"}

// sample is the sample payload of a kind, as an app's data URL would answer it.
func sample(kind string) string {
	raw, err := templateSamples.ReadFile("testdata/template/" + kind + ".json")
	if err != nil {
		panic(err)
	}
	return string(raw)
}

// card lays out one card of a payload with the sample's title and clock, and
// returns the view: its state, its notes and the body under its header.
func card(kind, size string, phone bool, payload string) templateView {
	v := templateView{
		Kind: kind, Size: size, Phone: phone, Mode: uikit.ModeLight, State: templateStateData,
		Title: goldenTitles[kind], now: goldenNow, fetched: goldenNow.Add(-5 * time.Minute),
	}
	v.obj, _ = templateFields([]byte(payload))
	v.layout()
	return v
}

func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", "template", "golden", name)
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v (run `go test ./internal/service -run Template -update` to write the golden pages)", name, err)
	}
	if !bytes.Equal(append(got, '\n'), want) {
		t.Errorf("%s differs from its golden page. Check the change by hand, then run with -update.\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

// templateMatrix is every combination the golden pages are written for: the
// three templates, s / m / l (desktop & phone) plus xl (desktop), and the
// three modes.
func templateMatrix() []string {
	var names []string
	for _, kind := range []string{TemplateMetric, TemplateList, TemplateStatus} {
		for _, size := range []string{"s", "m", "l"} {
			for _, mode := range uikit.Modes() {
				for _, phone := range []bool{false, true} {
					names = append(names, kind+"."+size+"."+string(mode)+"."+deviceName(phone))
				}
			}
		}
		for _, mode := range uikit.Modes() {
			names = append(names, kind+".xl."+string(mode)+".desktop")
		}
	}
	return names
}

// matrixCard is the sample card a matrix name stands for.
func matrixCard(name string) templateView {
	parts := strings.Split(name, ".")
	v := card(parts[0], parts[1], parts[3] == "phone", sample(parts[0]))
	v.Mode = uikit.Mode(parts[2])
	return v
}

func deviceName(phone bool) string {
	if phone {
		return "phone"
	}
	return "desktop"
}

func TestRenderTemplateGolden(t *testing.T) {
	if len(templateMatrix()) != 63 {
		t.Fatalf("the matrix has %d pages, want 63", len(templateMatrix()))
	}
	for _, name := range templateMatrix() {
		t.Run(name, func(t *testing.T) {
			v := matrixCard(name)
			checkGolden(t, name+".html", renderTemplate(v))
			if v.State != templateStateData {
				t.Errorf("state = %s, want %s", v.State, templateStateData)
			}
		})
	}
}

// TestRenderTemplateStatesGolden covers the pages that stand without usable
// data: none yet, none that is usable, a data source that failed, and data
// past its expiry.
func TestRenderTemplateStatesGolden(t *testing.T) {
	for _, kind := range []string{TemplateMetric, TemplateList, TemplateStatus} {
		states := []struct {
			name string
			make func(kind, size string, phone bool) templateView
		}{
			{"empty", func(kind, size string, phone bool) templateView {
				return card(kind, size, phone, `{}`)
			}},
			{"notobject", func(kind, size string, phone bool) templateView {
				v := card(kind, size, phone, `{}`)
				v.Empty = "接口返回的不是 JSON 对象"
				return v
			}},
			{"failed", func(kind, size string, phone bool) templateView {
				v := card(kind, size, phone, `{}`)
				v.State, v.Empty, v.Reload = templateStateFailed, fetchErrorText("http 503"), widgetDataRetryPageSlow
				return v
			}},
			{"loading", func(kind, size string, phone bool) templateView {
				v := card(kind, size, phone, `{}`)
				v.State, v.Reload = templateStateLoading, widgetDataRetryPage
				return v
			}},
			{"stale", func(kind, size string, phone bool) templateView {
				v := card(kind, size, phone, sample(kind))
				v.State = templateStateStale
				v.layout()
				return v
			}},
		}
		for _, st := range states {
			for _, at := range []struct {
				size  string
				phone bool
			}{{"m", false}, {"s", true}} {
				name := kind + "." + st.name + "." + at.size
				t.Run(name, func(t *testing.T) {
					checkGolden(t, name+".html", renderTemplate(st.make(kind, at.size, at.phone)))
				})
			}
		}
	}
}

// literalColour is the rule of the web's check:hex, which the lint of hosted
// pages will apply too: no colour may be written out, only tokens used.
var literalColour = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|\brgba?\(|\bhsla?\(|\boklch\(`)

// TestTemplatePagesUseTokensOnly checks that every page the renderer writes,
// and its stylesheet, would pass the lint of hosted pages.
func TestTemplatePagesUseTokensOnly(t *testing.T) {
	for _, name := range templateMatrix() {
		if loc := literalColour.FindString(string(renderTemplate(matrixCard(name)))); loc != "" {
			t.Errorf("%s: the page writes the colour %q", name, loc)
		}
	}
	for _, phone := range []bool{false, true} {
		if loc := literalColour.FindString(templateCSS(phone)); loc != "" {
			t.Errorf("stylesheet (phone=%v) writes the colour %q", phone, loc)
		}
	}
}

// TestTemplatePagesAreBalanced counts the tags the renderer opens and closes.
func TestTemplatePagesAreBalanced(t *testing.T) {
	for _, name := range templateMatrix() {
		page := string(renderTemplate(matrixCard(name)))
		for _, tag := range []string{"div", "span", "i", "b", "strong", "small", "head", "body", "html"} {
			opens := strings.Count(page, "<"+tag+">") + strings.Count(page, "<"+tag+" ")
			if closes := strings.Count(page, "</"+tag+">"); opens != closes {
				t.Errorf("%s: <%s> opened %d times, closed %d", name, tag, opens, closes)
			}
		}
		if !strings.HasSuffix(page, "</html>") {
			t.Errorf("%s: the page does not end with </html>", name)
		}
	}
}

// tplCase is one card of a payload and what it must and must not hold.
type tplCase struct {
	name, kind, size string
	phone            bool
	payload          string
	state, empty     string
	has, lacks       []string
	// counts are substrings of the body and how often each must be in it.
	counts map[string]int
}

const row = `class="tp-row"`

func TestTemplateTolerance(t *testing.T) {
	long := strings.Repeat("字", 200)
	cases := []tplCase{
		// metric
		{"metric without value is empty", TemplateMetric, "s", false, `{"label":"室外温度"}`, templateStateEmpty, "接口没有返回 value", nil, []string{"tp-main"}, nil},
		{"metric with a null value is empty", TemplateMetric, "s", false, `{"value":null}`, templateStateEmpty, "接口没有返回 value", nil, nil, nil},
		{"metric takes a number for its value", TemplateMetric, "s", false, `{"value":12.50,"unit":"℃"}`, templateStateData, "",
			[]string{`<div class="hero">12.50<small>℃</small></div>`}, nil, nil},
		{"metric leaves out fields of the wrong type", TemplateMetric, "s", false, `{"value":"1","label":["x"],"caption":{"a":1},"unit":5}`, templateStateData, "",
			[]string{`<small>5</small>`}, []string{"tp-k", "capn"}, nil},
		{"metric progress has to be a share", TemplateMetric, "m", false, `{"value":"1","progress":1.5}`, templateStateData, "", nil, []string{"tp-prog"}, nil},
		{"metric takes progress from a string", TemplateMetric, "m", false, `{"value":"1","progress":"0.5"}`, templateStateData, "",
			[]string{`<div class="tp-pct">50%</div>`, `style="width:50%"`}, nil, nil},
		{"metric badge needs a text", TemplateMetric, "s", false, `{"value":"1","badge":{"state":"ok"}}`, templateStateData, "", nil, []string{"chip"}, nil},
		{"metric badge of an unknown state", TemplateMetric, "s", false, `{"value":"1","badge":{"text":"好","state":"fine"}}`, templateStateData, "",
			[]string{`<span class="chip">好</span>`}, []string{`chip ok`, `chip warn`}, nil},
		{"metric badge in warn", TemplateMetric, "s", false, `{"value":"1","badge":{"text":"偏冷","state":"warn"}}`, templateStateData, "",
			[]string{`<span class="chip warn">偏冷</span>`}, nil, nil},
		{"metric stats on m: two at most, unusable ones skipped", TemplateMetric, "m", false,
			`{"value":"1","progress":0.5,"stats":[{"label":"最高","value":18,"unit":"℃"},{"value":"2"},{"label":"c","value":true},{"label":"风速","value":"3"}]}`,
			templateStateData, "",
			[]string{`<div class="tp-stats"><div class="st"><span>最高</span><strong>18<small>℃</small></strong></div><div class="st"><strong>2</strong></div></div>`, `style="width:50%"`},
			[]string{"风速"}, nil},
		{"metric shows no stats on s", TemplateMetric, "s", false, `{"value":"1","stats":[{"label":"a","value":1}]}`, templateStateData, "", nil, []string{"tp-stats"}, nil},
		{"metric shows four stats on l", TemplateMetric, "l", false,
			`{"value":"1","stats":[{"label":"a","value":1},{"label":"b","value":2},{"label":"c","value":3},{"label":"d","value":4},{"label":"e","value":5}]}`,
			templateStateData, "", nil, []string{"tp-fill", `>e<`}, map[string]int{`class="st"`: 4}},
		{"metric note is the bottom left", TemplateMetric, "s", false, `{"value":"1","note":"每小时更新"}`, templateStateData, "",
			[]string{`<div class="foot"><span>每小时更新</span></div>`}, nil, nil},
		{"title in the data replaces the app's name", TemplateList, "s", false, `{"title":"<b>日报</b>","items":["a"]}`, templateStateData, "",
			[]string{`<span class="ttl">&lt;b&gt;日报&lt;/b&gt;</span>`}, []string{"<b>日报"}, nil},
		{"every text from the data is escaped", TemplateMetric, "s", false, `{"label":"<b>x</b>","value":"<script>alert(1)</script>","caption":"a&b"}`, templateStateData, "",
			[]string{`&lt;script&gt;alert(1)&lt;/script&gt;`, `a&amp;b`}, []string{"<script>", "<b>"}, nil},
		{"control characters are dropped", TemplateMetric, "s", false, "{\"value\":\"1\\u0000\\n2\",\"label\":\"a\\u202eb\"}", templateStateData, "",
			[]string{`<div class="hero">12</div>`, `>ab<`}, []string{"\x00", "\n", "\u202e"}, nil},
		{"a long text is cut", TemplateMetric, "s", false, `{"value":"1","caption":"` + long + `"}`, templateStateData, "",
			nil, []string{strings.Repeat("字", 161)}, nil},

		// list
		{"list without items is empty", TemplateList, "s", false, `{}`, templateStateEmpty, "items 里没有可显示的条目", nil, nil, nil},
		{"list whose items are no array is empty", TemplateList, "s", false, `{"items":"x"}`, templateStateEmpty, "items 里没有可显示的条目", nil, nil, nil},
		{"list of what is no item is empty", TemplateList, "s", false, `{"items":[[],null,true]}`, templateStateEmpty, "items 里没有可显示的条目", nil, nil, nil},
		{"list takes bare strings and numbers for titles", TemplateList, "l", false, `{"items":["标题一",3,null,{"meta":"只有说明"},{"x":1}]}`, templateStateData, "",
			[]string{`<span class="tp-x">标题一</span>`, `<span class="tp-x">3</span>`, `<span class="tp-x">只有说明</span>`}, []string{`class="tp-m"`, `<span class="tp-x">` + `</span>`}, map[string]int{row: 4, `（无标题）`: 1}},
		{"list shows images from http(s) only", TemplateList, "l", false,
			`{"items":[{"title":"a","image":"javascript:alert(1)"},{"title":"b","image":"/rel.jpg"},{"title":"c","image":"https://example.com/c.jpg"},{"title":"d","image":"http://user:pw@example.com/d.jpg"}]}`,
			templateStateData, "", []string{`<img src="https://example.com/c.jpg" alt="">`}, []string{"javascript:", "/rel.jpg", "user:pw"}, map[string]int{`class="tp-img"`: 4, `<img `: 1}},
		{"list on s shows the rows that fit and counts the rest", TemplateList, "s", false, `{"items":["一","二","三","四","五","六"]}`, templateStateData, "",
			[]string{"+3 更多"}, nil, map[string]int{row: 3}},
		{"list on a phone held sideways gives a row to the count", TemplateList, "s", true, `{"items":["一","二","三","四","五","六"]}`, templateStateData, "",
			[]string{"+4 更多"}, nil, map[string]int{row: 2}},
		{"list that fits has no bottom line", TemplateList, "s", true, `{"items":["一","二","三"]}`, templateStateData, "",
			[]string{`<span class="tp-x">三</span>`}, []string{"更多", `class="foot"`}, map[string]int{row: 3}},
		{"list header counts what it got", TemplateList, "m", false, `{"items":["一","二"]}`, templateStateData, "",
			[]string{`<span class="meta">2 条</span>`}, []string{"更多"}, nil},
		{"list dots follow the states, the rest is neutral", TemplateList, "l", false, `{"items":[{"title":"a","state":"warn"},{"title":"b"},{"title":"c","state":"oops"}]}`, templateStateData, "",
			[]string{`<i class="dot warn" aria-hidden="true"></i><span class="tp-x">a</span>`, `<i class="dot off" aria-hidden="true"></i><span class="tp-x">b</span>`}, []string{`dot bad`}, map[string]int{`class="dot off"`: 2}},
		{"list without states has no dots", TemplateList, "l", false, `{"items":[{"title":"a"}]}`, templateStateData, "", nil, []string{`class="dot`}, nil},
		{"list row with tag and note", TemplateList, "m", false, `{"items":[{"title":"a","tag":"天气","meta":"08:00"}]}`, templateStateData, "",
			[]string{`<span class="tp-tag">天气</span><span class="tp-m">08:00</span>`}, nil, nil},
		{"list on l holds six rows of text", TemplateList, "l", false, `{"items":["1","2","3","4","5","6","7","8","9"]}`, templateStateData, "",
			[]string{"+3 更多"}, nil, map[string]int{row: 6}},
		{"list on l holds five rows of images", TemplateList, "l", false, imageItems(6), templateStateData, "",
			[]string{"+1 更多"}, nil, map[string]int{`class="tp-img"`: 5}},
		{"list on l holds four rows of images on a phone", TemplateList, "l", true, imageItems(5), templateStateData, "",
			[]string{"+1 更多"}, nil, map[string]int{`class="tp-img"`: 4}},

		// status
		{"status without states is empty", TemplateStatus, "s", false, `{"title":"x"}`, templateStateEmpty, "states 里没有可显示的项", nil, nil, nil},
		{"status skips what is no item and what has no label", TemplateStatus, "s", false, `{"states":["x",null,{"value":1,"max":2},{"label":"a"}]}`, templateStateData, "",
			[]string{`<span class="tp-x">a</span>`}, []string{"tp-bars"}, map[string]int{row: 1}},
		{"a status item is a bar only with a value and a maximum", TemplateStatus, "l", false,
			`{"states":[{"label":"a","value":1},{"label":"b","max":2},{"label":"c","value":1,"max":0},{"label":"d","state":"ok","value":5,"max":4},{"label":"e","state":"ok","value":"1","max":"4"}]}`,
			templateStateData, "", []string{`<b>5 / 4<span class="tp-bp"> · 100%</span></b></div><div class="bar"><b class="" style="width:100%"></b></div>`, `<b>1 / 4<span class="tp-bp"> · 25%</span></b></div><div class="bar"><b class="" style="width:25%"></b></div>`},
			nil, map[string]int{row: 3, `class="tp-bi"`: 2}},
		{"status header counts what is fine and the line counts the rest", TemplateStatus, "s", false, sample(TemplateStatus), templateStateData, "",
			[]string{`<span class="meta">3 / 7 正常</span>`, `3 正常 / 2 注意 / 1 异常 / 1 未知，另有 5 项未显示`}, nil, map[string]int{row: 1, `class="tp-bi"`: 1}},
		{"status all fine says so", TemplateStatus, "m", false, `{"states":[{"label":"a","state":"ok"},{"label":"b","state":"ok"}]}`, templateStateData, "",
			[]string{`<span class="meta">全部正常</span>`}, []string{`class="foot"`}, nil},
		{"status on s keeps what is not fine: the bad row and the warn bar", TemplateStatus, "s", false, sample(TemplateStatus), templateStateData, "",
			[]string{`<b>5.4 / 8 TB<span class="tp-bp"> · 68%</span></b></div><div class="bar"><b class="warn" style="width:68%"></b></div>`, `<i class="dot bad" aria-hidden="true"></i><span class="tp-x">db</span>`}, []string{"系统盘", "照片备份盘", "camera", "tp-cells"},
			map[string]int{row: 1, `class="tp-bi"`: 1}},
		{"status on s on a phone keeps what is not fine too", TemplateStatus, "s", true, sample(TemplateStatus), templateStateData, "",
			[]string{"另有 5 项未显示"}, []string{"系统盘", "照片备份盘"}, map[string]int{row: 1, `class="tp-bi"`: 1}},
		{"status on l: three bars, three rows and the cells, the fine row is what gives way", TemplateStatus, "l", false, sample(TemplateStatus), templateStateData, "",
			[]string{"照片备份盘", "系统盘", `<i class="warn" aria-hidden="true"></i><i class="off" aria-hidden="true"></i>`, `共 7 项</span><span>5分钟前</span>`, `另有 1 项未显示`}, []string{"camera"},
			map[string]int{row: 3, `class="tp-bi"`: 3, `class="tp-cells"><i`: 1}},
		{"status on l on a phone: two bars and the three rows that are not fine", TemplateStatus, "l", true, sample(TemplateStatus), templateStateData, "",
			[]string{"照片备份盘", "图库", "另有 2 项未显示"}, []string{"系统盘", "camera"}, map[string]int{row: 3, `class="tp-bi"`: 2}},
		{"status that fits keeps the order of the data", TemplateStatus, "l", false,
			`{"states":[{"label":"ok bar","state":"ok","value":1,"max":2},{"label":"ok row","state":"ok"},{"label":"bad row","state":"bad"}]}`,
			templateStateData, "", []string{`tp-bars"><div class="tp-bi"><div class="tp-bh"><span>ok bar</span>`, `<div class="tp-list"><div class="tp-row"><i class="dot" aria-hidden="true"></i><span class="tp-x">ok row</span></div><div class="tp-row"><i class="dot bad"`}, []string{"未显示"}, nil},
		{"status rows on s: three on a desktop", TemplateStatus, "s", false, `{"states":[{"label":"a","state":"ok"},{"label":"b","state":"ok"},{"label":"c","state":"ok"},{"label":"d","state":"ok"}]}`, templateStateData, "",
			[]string{"另有 1 项未显示"}, nil, map[string]int{row: 3}},
		{"status rows on s: two on a phone", TemplateStatus, "s", true, `{"states":[{"label":"a","state":"ok"},{"label":"b","state":"ok"},{"label":"c","state":"ok"},{"label":"d","state":"ok"}]}`, templateStateData, "",
			[]string{"另有 2 项未显示"}, nil, map[string]int{row: 2}},
		{"status row with its note", TemplateStatus, "m", false, `{"states":[{"label":"db","state":"bad","detail":"已退出 (137)"}]}`, templateStateData, "",
			[]string{`<i class="dot bad" aria-hidden="true"></i><span class="tp-x">db</span><span class="tp-m">已退出 (137)</span>`}, nil, nil},

		{"a status item without a state is unknown, not fine", TemplateStatus, "m", false, `{"states":[{"label":"a"},{"label":"b","state":"oops"},{"label":"c","state":"ok"}]}`, templateStateData, "",
			[]string{`<span class="meta">1 / 3 正常</span>`, `<span>1 正常 / 2 未知，另有 1 项未显示</span>`, `<i class="dot off" aria-hidden="true"></i><span class="tp-x">a</span>`}, nil, nil},

		// xl
		{"metric xl uses two-column layout with four stats", TemplateMetric, "xl", false, sample(TemplateMetric), templateStateData, "",
			[]string{`class="tp-xlm"`, `class="tp-stats"`, `class="tp-pct"`}, nil, map[string]int{`class="st"`: 4}},
		{"metric xl without stats uses single column", TemplateMetric, "xl", false, `{"value":"12","unit":"℃"}`, templateStateData, "",
			[]string{`class="tp-xlm tp-one"`}, []string{`class="tp-stats"`}, nil},
		{"list xl holds six image rows in two columns", TemplateList, "xl", false, imageItems(7), templateStateData, "",
			[]string{`class="tp-imgs tp-imgs-xl"`, `+1 更多`}, nil, map[string]int{`class="tp-img"`: 6}},
		{"list xl holds up to twelve text rows in two columns", TemplateList, "xl", false,
			`{"items":["1","2","3","4","5","6","7","8","9","10","11","12","13","14"]}`, templateStateData, "",
			[]string{`class="tp-list tp-list-xl"`, `+2 更多`}, nil, map[string]int{row: 12}},
		{"status xl shows three bars, six rows, cells strip and keeps abnormal items", TemplateStatus, "xl", false,
			`{"states":[` +
				`{"label":"b1","state":"ok","value":1,"max":2},` +
				`{"label":"b2","state":"warn","value":3,"max":4},` +
				`{"label":"b3","state":"ok","value":5,"max":6},` +
				`{"label":"b4","state":"bad","value":7,"max":8},` +
				`{"label":"r1","state":"ok"},{"label":"r2","state":"ok"},{"label":"r3","state":"ok"},` +
				`{"label":"r4","state":"ok"},{"label":"r5","state":"ok"},{"label":"r6","state":"warn"},` +
				`{"label":"r7","state":"bad"}]}`, templateStateData, "",
			[]string{`class="tp-xls"`, `class="tp-bars tp-xls-bars"`, `class="tp-list tp-xls-list"`, `class="tp-cells-wrap"`, `b4`, `r7`, `另有 2 项未显示`},
			[]string{`>b3<`, `>r5<`}, map[string]int{row: 6, `class="tp-bi"`: 3}},
		{"status xl with rows only uses single column", TemplateStatus, "xl", false,
			`{"states":[{"label":"r1","state":"ok"},{"label":"r2","state":"bad"}]}`, templateStateData, "",
			[]string{`class="tp-xls tp-one"`, `class="tp-list tp-xls-list"`}, []string{`class="tp-bars`}, map[string]int{row: 2}},

		// otherwise
		{"an unknown kind is empty", "gauge", "s", false, `{"value":"1"}`, templateStateEmpty, "未知的模板类型 gauge", nil, nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := card(tc.kind, tc.size, tc.phone, tc.payload)
			if v.State != tc.state {
				t.Errorf("state = %s, want %s", v.State, tc.state)
			}
			if tc.empty != "" && v.Empty != tc.empty {
				t.Errorf("empty line = %q, want %q", v.Empty, tc.empty)
			}
			page := withoutStyle(string(renderTemplate(v)))
			for _, s := range tc.has {
				if !strings.Contains(page, s) {
					t.Errorf("the card lacks %q in\n%s", s, page)
				}
			}
			for _, s := range tc.lacks {
				if strings.Contains(page, s) {
					t.Errorf("the card must not have %q in\n%s", s, page)
				}
			}
			for s, want := range tc.counts {
				if got := strings.Count(v.body, s); got != want {
					t.Errorf("%q is in the body %d times, want %d\n%s", s, got, want, v.body)
				}
			}
		})
	}
}

// withoutStyle strips the page's stylesheet, so that a case can ask for a
// text to be absent from everything a card shows.
func withoutStyle(page string) string {
	before, after, _ := strings.Cut(page, "<style>")
	_, after, _ = strings.Cut(after, "</style>")
	return before + after
}

// imageItems is a list of n items that each have an image.
func imageItems(n int) string {
	items := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		items = append(items, `{"title":"`+strconv.Itoa(i)+`","image":"https://example.com/`+strconv.Itoa(i)+`.jpg"}`)
	}
	return `{"items":[` + strings.Join(items, ",") + `]}`
}

// TestTemplatePageReload checks which pages load themselves again: those
// waiting for data do, a card with data on it does not.
func TestTemplatePageReload(t *testing.T) {
	script := func(d time.Duration) string {
		return `<script>setTimeout(function(){location.reload()},` + strconv.FormatInt(d.Milliseconds(), 10) + `)</script>`
	}
	waiting := card(TemplateMetric, "m", false, `{}`)
	waiting.State, waiting.Reload = templateStateLoading, widgetDataRetryPage
	failed := waiting
	failed.State, failed.Reload = templateStateFailed, widgetDataRetryPageSlow
	stale := card(TemplateMetric, "m", false, sample(TemplateMetric))
	stale.State = templateStateStale
	stale.layout()
	cases := map[string]struct {
		v    templateView
		want string
	}{
		"waiting":   {waiting, script(widgetDataRetryPage)},
		"failed":    {failed, script(widgetDataRetryPageSlow)},
		"stale":     {stale, ""},
		"with data": {card(TemplateMetric, "m", false, sample(TemplateMetric)), ""},
		"no source": {func() templateView { v := waiting; v.State, v.Reload = templateStateEmpty, 0; return v }(), ""},
	}
	for name, tc := range cases {
		page := string(renderTemplate(tc.v))
		if got := scriptRe.FindString(page); got != tc.want {
			t.Errorf("%s: the page carries %q, want %q", name, got, tc.want)
		}
	}
}

var scriptRe = regexp.MustCompile(`<script>.*?</script>`)

// TestTemplateStaleNote checks what a card says whose data is past its expiry.
func TestTemplateStaleNote(t *testing.T) {
	v := card(TemplateMetric, "m", false, sample(TemplateMetric))
	v.State = templateStateStale
	v.layout()
	page := string(renderTemplate(v))
	if !strings.Contains(page, `<span class="meta tp-warn">更新失败 · 5分钟前</span>`) {
		t.Errorf("a stale card must say so in its header:\n%s", page)
	}
}

func TestRelativeTime(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		ago  time.Duration
		want string
	}{
		{-time.Minute, "刚刚"},
		{30 * time.Second, "刚刚"},
		{59 * time.Second, "刚刚"},
		{time.Minute, "1分钟前"},
		{5 * time.Minute, "5分钟前"},
		{59 * time.Minute, "59分钟前"},
		{time.Hour, "1小时前"},
		{3 * time.Hour, "3小时前"},
		{23 * time.Hour, "23小时前"},
		{24 * time.Hour, "1天前"},
		{6 * 24 * time.Hour, "6天前"},
		{7 * 24 * time.Hour, "11月20日"},
	}
	for _, tc := range cases {
		if got := relativeTime(at.Add(tc.ago), at); got != tc.want {
			t.Errorf("%v ago = %q, want %q", tc.ago, got, tc.want)
		}
	}
}

func TestTemplateDataState(t *testing.T) {
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	ms := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	cases := []struct {
		name    string
		hasURL  bool
		row     *store.WidgetDataRow
		state   string
		detail  string
		reloads bool
	}{
		{"no data source", false, nil, templateStateEmpty, "这个模板没有配置数据接口", false},
		{"never fetched", true, nil, templateStateLoading, "", true},
		{"first fetch failed", true, &store.WidgetDataRow{Payload: "", LastError: "unreachable", ErrorAt: ms(time.Second)}, templateStateFailed, "连不上接口", true},
		{"fresh", true, &store.WidgetDataRow{Payload: `{"value":"1"}`, FetchedAt: ms(time.Minute), ExpiresAt: now.Add(9 * time.Minute).UnixMilli()}, templateStateData, "", false},
		{"no expiry", true, &store.WidgetDataRow{Payload: `{"value":"1"}`, FetchedAt: ms(48 * time.Hour), ExpiresAt: 0}, templateStateData, "", false},
		{"just past its expiry, inside the grace", true, &store.WidgetDataRow{Payload: `{"value":"1"}`, FetchedAt: ms(10 * time.Minute), ExpiresAt: ms(10 * time.Second)}, templateStateData, "", false},
		{"past its expiry, a fetch may still come", true, &store.WidgetDataRow{Payload: `{"value":"1"}`, FetchedAt: ms(time.Hour), ExpiresAt: ms(5 * time.Minute)}, templateStateLoading, "", true},
		{"past its expiry and failing since", true, &store.WidgetDataRow{Payload: `{"value":"1"}`, FetchedAt: ms(time.Hour), ExpiresAt: ms(5 * time.Minute), LastError: "http 503", ErrorAt: ms(4 * time.Minute)}, templateStateStale, "", false},
		{"failing before the expiry only is still a wait", true, &store.WidgetDataRow{Payload: `{"value":"1"}`, FetchedAt: ms(time.Hour), ExpiresAt: ms(5 * time.Minute), LastError: "timeout", ErrorAt: ms(10 * time.Minute)}, templateStateLoading, "", true},
	}
	for _, tc := range cases {
		var row store.WidgetDataRow
		hasRow := tc.row != nil
		if hasRow {
			row = *tc.row
		}
		state, detail, reload := templateDataState(tc.hasURL, hasRow, row, now)
		if state != tc.state || detail != tc.detail || (reload > 0) != tc.reloads {
			t.Errorf("%s: state %s, detail %q, reload %v; want %s, %q, %v", tc.name, state, detail, reload, tc.state, tc.detail, tc.reloads)
		}
	}
}

func TestTemplateSize(t *testing.T) {
	sizes := func(s ...uikit.Size) []uikit.Size { return s }
	cases := []struct {
		asked string
		decl  []uikit.Size
		phone bool
		want  string
	}{
		{"s", sizes(uikit.SizeS, uikit.SizeM), false, "s"},
		{"m", sizes(uikit.SizeS, uikit.SizeM), true, "m"},
		{"l", sizes(uikit.SizeL), false, "l"},
		{"xl", sizes(uikit.SizeXL), false, "xl"},
		{"xl", sizes(uikit.SizeXL), true, "l"},
		{"", sizes(uikit.SizeM), false, "m"},
		{"", sizes(uikit.SizeXL), false, "xl"},
		{"", sizes(uikit.SizeXL), true, "l"},
		{"", nil, false, "s"},
		{"icon", sizes(uikit.SizeL), false, "l"},
		{"bogus", sizes(uikit.SizeS), false, "s"},
		{"m", sizes(uikit.SizeS), false, "m"}, // a size the declaration does not cover still has a layout
	}
	for _, tc := range cases {
		got := templateSize(tc.asked, WidgetDecl{Sizes: tc.decl}, tc.phone)
		if got != tc.want {
			t.Errorf("asked %q of %v on phone=%v: layout %s, want %s", tc.asked, tc.decl, tc.phone, got, tc.want)
		}
	}
}

func TestFetchErrorText(t *testing.T) {
	cases := map[string]string{
		"timeout":     "接口在 5 秒内没有响应",
		"http 503":    "接口返回了 HTTP 503",
		"not json":    "接口返回的不是 JSON",
		"too large":   "接口返回的内容超过 256 KiB",
		"bad url":     "数据接口的地址不是 http(s)",
		"unreachable": "连不上接口",
		"weird":       "取数失败：weird",
	}
	for stored, want := range cases {
		if got := fetchErrorText(stored); got != want {
			t.Errorf("%q reads %q, want %q", stored, got, want)
		}
	}
}

// TestValidateWidgetsDataURLHint checks that a bad data URL is refused with
// both hints: how an address has to look, and that it must carry no key.
func TestValidateWidgetsDataURLHint(t *testing.T) {
	bad := []WidgetDecl{{Name: "now", Source: WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeM},
		Template: &WidgetTemplate{Kind: TemplateMetric, DataURL: "ftp://192.168.1.10/api"}}}
	err := validateWidgets("link", bad)
	if errCode(err) != "invalid_widget" {
		t.Fatalf("err = %v, want invalid_widget", err)
	}
	for _, want := range []string{"http(s)", "keys or tokens"} {
		if !strings.Contains(fixHint(err), want) {
			t.Errorf("fix hint %q lacks %q", fixHint(err), want)
		}
	}
	good := []WidgetDecl{{Name: "now", Source: WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeM},
		Template: &WidgetTemplate{Kind: TemplateMetric, DataURL: "http://127.0.0.1:7799/api"}}}
	if err := validateWidgets("link", good); err != nil {
		t.Errorf("a loopback data URL is allowed (Hearth fetches it itself): %v", err)
	}
}

// ---- the service method -------------------------------------------------------

func mustPutWidgetData(t *testing.T, st *store.Store, row store.WidgetDataRow) {
	t.Helper()
	if err := st.PutWidgetData(bg, row); err != nil {
		t.Fatal(err)
	}
}

// TestResolveTemplatePages renders one template widget through the service
// with every kind of cached data behind it.
func TestResolveTemplatePages(t *testing.T) {
	svc, st := newUITest(t)
	now := time.Unix(2000, 0)
	ms := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	const widgets = `[{"name":"now","source":"template","sizes":["s","m"],"refresh":300,"template":{"kind":"metric","data_url":"http://127.0.0.1:7799/api"}},` +
		`{"name":"page","sizes":["l"],"refresh":0}]`
	mustInsert := func(id, name, ws, icon string) {
		t.Helper()
		err := st.InsertApp(bg, store.App{ID: id, HostID: "local", Name: name, Kind: "link", Owner: "tester", Source: "manual",
			Status: "active", URL: "http://192.168.1.10:8080/", Widgets: ws, CreatedAt: 1, UpdatedAt: 1})
		if err != nil {
			t.Fatal(err)
		}
		if icon != "" {
			if err := st.WithTx(bg, func(tx *store.Tx) error { return tx.SetAppAppearance(bg, id, name, icon, 1) }); err != nil {
				t.Fatal(err)
			}
		}
	}
	mustInsert("weather", "Weather", widgets, "")
	mustInsert("emoji", "Photos", `[{"name":"today","source":"template","sizes":["l"],"refresh":0,"template":{"kind":"list"}}]`, `{"src":"🌼"}`)
	mustInsert("bare", "NAS", `[{"name":"disk","source":"template","sizes":["xl"],"refresh":600,"template":{"kind":"status"}}]`, "")

	const ask = `size=m&mode=light&device=desktop`
	render := func(appID, name, query string) (string, bool, error) {
		t.Helper()
		q, _ := url.ParseQuery(query)
		page, ok, err := svc.ResolveTemplate(bg, appID, name, widgetproxy.TemplateParams{
			Size: q.Get("size"), Phone: q.Get("device") == "phone", Mode: uikit.Mode(q.Get("mode")),
		})
		return string(page), ok, err
	}
	// askedFor drains the requests for data the pages made.
	askedFor := func() []widgetKey {
		var keys []widgetKey
		for {
			select {
			case k := <-svc.widgetData:
				keys = append(keys, k)
			default:
				return keys
			}
		}
	}

	// No data yet, and a source to fetch: the page waits and asks for the data.
	page, ok, err := render("weather", "now", ask)
	if err != nil || !ok {
		t.Fatalf("page, ok, err = %d bytes, %v, %v", len(page), ok, err)
	}
	if !strings.Contains(page, `data-state="loading"`) || !strings.Contains(page, `location.reload()},12000)`) || strings.Contains(page, `<div class="wh">`) {
		t.Errorf("a page that waits shows the skeleton alone and reloads:\n%s", withoutStyle(page))
	}
	if got := askedFor(); len(got) != 1 || got[0] != (widgetKey{"weather", "now"}) {
		t.Errorf("the page asked for %v, want the data of weather/now", got)
	}

	// Data that is good is shown, with the app's name and first letter.
	mustPutWidgetData(t, st, store.WidgetDataRow{AppID: "weather", WidgetName: "now", Payload: sample(TemplateMetric), SourceMode: "pull", FetchedAt: ms(-5 * time.Minute), ExpiresAt: ms(5 * time.Minute)})
	page, ok, err = render("weather", "now", ask)
	if err != nil || !ok || !strings.Contains(page, `data-state="data"`) {
		t.Fatalf("page, ok, err = %d bytes, %v, %v\n%s", len(page), ok, err, page)
	}
	for _, want := range []string{`<span class="mini">W</span><span class="ttl">Weather</span><span class="meta">5分钟前</span>`, `<div class="hero">12<small>℃</small></div>`, `data-mode="light" data-device="desktop" data-size="m"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(page, "<script>") || len(askedFor()) != 0 {
		t.Error("a page with good data neither reloads nor asks for data")
	}

	// What was asked for is what is rendered with (xl on phone folds to l; xl on desktop uses xl).
	page, _, err = render("weather", "now", "size=xl&mode=night&device=phone")
	if err != nil {
		t.Fatal(err)
	}
	if before, _, _ := strings.Cut(page, "<style>"); !strings.Contains(before, `data-mode="night" data-device="phone" data-size="l"`) {
		t.Errorf("night on a phone at xl is the l layout:\n%s", page)
	}
	page, _, err = render("weather", "now", "size=xl&mode=dark&device=desktop")
	if err != nil {
		t.Fatal(err)
	}
	if before, _, _ := strings.Cut(page, "<style>"); !strings.Contains(before, `data-mode="dark" data-device="desktop" data-size="xl"`) || !strings.Contains(page, `class="w tp tp-xl tp-metric"`) {
		t.Errorf("dark on desktop at xl is the xl layout:\n%s", page)
	}

	// Past its expiry, with every fetch since failing: the old data stays, noted.
	mustPutWidgetData(t, st, store.WidgetDataRow{AppID: "weather", WidgetName: "now", Payload: sample(TemplateMetric), SourceMode: "pull", FetchedAt: ms(-time.Hour), ExpiresAt: ms(-5 * time.Minute), LastError: "http 503", ErrorAt: ms(-4 * time.Minute)})
	page, _, _ = render("weather", "now", ask)
	if !strings.Contains(page, `data-state="stale"`) || !strings.Contains(page, `更新失败 · 1小时前`) || strings.Contains(page, "<script>") {
		t.Errorf("stale data is shown with a note and no reload:\n%s", withoutStyle(page))
	}

	// Past its expiry with no fetch since: it waits, and asks.
	mustPutWidgetData(t, st, store.WidgetDataRow{AppID: "weather", WidgetName: "now", Payload: sample(TemplateMetric), SourceMode: "pull", FetchedAt: ms(-time.Hour), ExpiresAt: ms(-5 * time.Minute)})
	page, _, _ = render("weather", "now", ask)
	if !strings.Contains(page, `data-state="loading"`) || len(askedFor()) != 1 {
		t.Errorf("data past its expiry waits for a fetch:\n%s", withoutStyle(page))
	}

	// Just past its expiry, inside the grace: still shown.
	mustPutWidgetData(t, st, store.WidgetDataRow{AppID: "weather", WidgetName: "now", Payload: sample(TemplateMetric), SourceMode: "pull", FetchedAt: ms(-5 * time.Minute), ExpiresAt: ms(-10 * time.Second)})
	page, _, _ = render("weather", "now", ask)
	if !strings.Contains(page, `data-state="data"`) || strings.Contains(page, "更新失败") {
		t.Errorf("data just past its expiry is shown without a note:\n%s", withoutStyle(page))
	}

	// No data, and the last fetch failed: said so, and asked again in a while.
	mustPutWidgetData(t, st, store.WidgetDataRow{AppID: "weather", WidgetName: "now", Payload: "", SourceMode: "pull", FetchedAt: 0, ExpiresAt: 0, LastError: "http 503", ErrorAt: ms(-time.Minute)})
	page, _, _ = render("weather", "now", ask)
	if !strings.Contains(page, `data-state="failed"`) || !strings.Contains(page, `暂时取不到数据</div><div class="tp-ed">接口返回了 HTTP 503</div>`) || !strings.Contains(page, `location.reload()},60000)`) {
		t.Errorf("a failed source is said so:\n%s", withoutStyle(page))
	}

	// No source to fetch from: empty, for good.
	page, _, _ = render("bare", "disk", ask)
	if !strings.Contains(page, `data-state="empty"`) || !strings.Contains(page, "这个模板没有配置数据接口") || strings.Contains(page, "<script>") {
		t.Errorf("a template without a data URL is empty and does not wait:\n%s", withoutStyle(page))
	}

	// An emoji icon is the header's square.
	page, _, _ = render("emoji", "today", ask)
	if !strings.Contains(page, `<span class="mini">🌼</span><span class="ttl">Photos</span>`) {
		t.Errorf("the header shows the app's emoji:\n%s", withoutStyle(page))
	}

	// What is no template is left to the caller, and what is not there is not found.
	if page, ok, err = render("weather", "page", ask); ok || err != nil || page != "" {
		t.Errorf("a page widget is no template: ok %v, err %v", ok, err)
	}
	if _, ok, err = render("weather", "nope", ask); ok || errCode(err) != "widget_not_found" {
		t.Errorf("an unknown widget: ok %v, err %v, want widget_not_found", ok, err)
	}
	if _, ok, err = render("ghost", "now", ask); ok || errCode(err) != "app_not_found" {
		t.Errorf("an unknown app: ok %v, err %v, want app_not_found", ok, err)
	}
}

// TestRequestWidgetDataNeverBlocks checks that asking for data is always
// answered at once, with nobody listening too.
func TestRequestWidgetDataNeverBlocks(t *testing.T) {
	svc, _ := newUITest(t)
	for i := 0; i < 200; i++ {
		svc.RequestWidgetData("weather", "now")
	}
	if got := len(svc.widgetData); got != cap(svc.widgetData) {
		t.Errorf("queued %d of %d requests", got, cap(svc.widgetData))
	}
}
