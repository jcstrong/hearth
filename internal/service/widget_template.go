package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"log/slog"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/widgetproxy"
)

// The kinds of a template widget, the values of template.kind.
const (
	TemplateMetric = "metric"
	TemplateList   = "list"
	TemplateStatus = "status"
)

// How a rendered template page stands with its data. It is the data-state of
// the page's root element.
const (
	templateStateData    = "data"    // data that is not past its expiry
	templateStateStale   = "stale"   // data past its expiry, and every fetch since then has failed
	templateStateEmpty   = "empty"   // there is nothing to show: no data source, or the data holds none of what the card shows
	templateStateFailed  = "failed"  // no data yet, and the last fetch failed
	templateStateLoading = "loading" // no data yet, and a fetch is on its way
)

// The UI service is what the widget proxy asks for a template.
var _ widgetproxy.TemplateRenderer = (*UIService)(nil)

// ResolveTemplate renders the template widget name of appID for the size,
// device and mode of p. ok is false when the widget is no template, and the
// caller serves it its own way. The page links no stylesheet: the caller adds
// the kit, as it does for every page it serves.
func (s *UIService) ResolveTemplate(ctx context.Context, appID, name string, p widgetproxy.TemplateParams) ([]byte, bool, error) {
	app, err := getApp(ctx, s.d.Store.Reads(), appID)
	if err != nil {
		return nil, false, err
	}
	for _, w := range parseWidgets(app.Widgets) {
		if w.Name != name {
			continue
		}
		if w.EffectiveSource() != WidgetSourceTemplate || w.Template == nil {
			return nil, false, nil
		}
		page, err := s.templatePage(ctx, app, w, p)
		return page, true, err
	}
	return nil, false, widgetNotFound(appID, name)
}

// templatePage is one rendered template page: what was asked for, the widget's
// declaration, the data the puller cached for it and the app it hangs on.
func (s *UIService) templatePage(ctx context.Context, app App, w WidgetDecl, p widgetproxy.TemplateParams) ([]byte, error) {
	now := s.d.Now()
	loc := s.locale(ctx)
	v := templateView{
		Kind: w.Template.Kind, Size: templateSize(p.Size, w, p.Phone), Phone: p.Phone, Mode: p.Mode, Locale: loc,
		Title: app.Name, Icon: s.templateIcon(ctx, app), State: templateStateEmpty, now: now, fetched: now,
	}
	row, err := s.d.Store.Reads().GetWidgetData(ctx, app.ID, w.Name)
	hasRow := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, storeErr(err, "failed to read the widget data")
	}
	v.State, v.Empty, v.Reload = templateDataState(w.Template.DataURL != "", hasRow, row, now, loc)
	if v.State == templateStateLoading || v.State == templateStateFailed {
		s.RequestWidgetData(app.ID, w.Name)
	}
	if v.State == templateStateData || v.State == templateStateStale {
		v.fetched = time.UnixMilli(row.FetchedAt)
		obj, isObject := templateFields([]byte(row.Payload))
		if !isObject {
			v.State, v.Empty = templateStateEmpty, i18n.T(loc, "template.err.notObject")
		}
		v.obj = obj
	}
	v.layout()
	return renderTemplate(v), nil
}

// templateIcon is the app's icon as the header of a card shows it. One that
// cannot be read leaves the card without: a card without its icon is still a
// card.
func (s *UIService) templateIcon(ctx context.Context, app App) IconMeta {
	raw, err := s.d.Store.Reads().AppIconDef(ctx, app.ID)
	if err != nil {
		slog.Warn("template: the app's icon could not be read", "app", app.ID, "err", err.Error())
		return IconMeta{}
	}
	def, err := parseIconDef(raw)
	if err != nil {
		slog.Warn("template: the app's icon could not be read", "app", app.ID, "err", err.Error())
		return IconMeta{}
	}
	meta, err := s.iconMeta(ctx, app, def)
	if err != nil {
		slog.Warn("template: the app's icon could not be resolved", "app", app.ID, "err", err.Error())
		return IconMeta{}
	}
	return meta
}

// templateDataState is where a template stands with the data cached for it,
// and how long its page waits before it loads itself again: a page waiting
// for data reloads, so it catches up without the card's own timer. Data past
// its expiry shows a skeleton only while a fetch may still bring new data;
// once one has failed since the expiry, the old data stays on screen, noted
// as stale, rather than a skeleton that may never go.
func templateDataState(hasURL, hasRow bool, row store.WidgetDataRow, now time.Time, loc ...i18n.Locale) (state, detail string, reload time.Duration) {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	switch {
	case !hasURL:
		// Nothing fetches for this template, so nothing is on its way either.
		return templateStateEmpty, i18n.T(l, "template.err.noURL"), 0
	case !hasRow:
		return templateStateLoading, "", widgetDataRetryPage
	case row.Payload == "":
		return templateStateFailed, fetchErrorText(row.LastError, l), widgetDataRetryPageSlow
	}
	expired := row.ExpiresAt > 0 && now.UnixMilli() >= row.ExpiresAt+widgetDataGrace.Milliseconds()
	switch {
	case expired && row.ErrorAt >= row.ExpiresAt:
		return templateStateStale, "", 0
	case expired:
		return templateStateLoading, "", widgetDataRetryPage
	}
	return templateStateData, "", 0
}

// templateSize is the layout a page is rendered with: the size the request
// names, or else the first one of the declaration. On a phone xl folds to l.
func templateSize(asked string, w WidgetDecl, phone bool) string {
	sz := uikit.Size(asked)
	if !sz.Valid() || sz == uikit.SizeIcon {
		sz = uikit.SizeS
		if len(w.Sizes) > 0 {
			sz = w.Sizes[0]
		}
	}
	return string(sz.ForDevice(phone))
}

// fetchErrorText says in a card's words what went wrong with a fetch; a
// stored text that names none of the known failures is shown as it is.
func fetchErrorText(lastError string, loc ...i18n.Locale) string {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	switch lastError {
	case fetchTimeout:
		return i18n.T(l, "template.err.timeout")
	case fetchUnreachable:
		return i18n.T(l, "template.err.unreachable")
	case fetchTooLarge:
		return i18n.T(l, "template.err.tooLarge")
	case fetchNotJSON:
		return i18n.T(l, "template.err.notJSON")
	case fetchBadURL:
		return i18n.T(l, "template.err.badURL")
	}
	if code, ok := strings.CutPrefix(lastError, fetchHTTPPrefix); ok {
		return i18n.T(l, "template.err.http", code)
	}
	return i18n.T(l, "template.err.fetch", lastError)
}

// RequestWidgetData asks for the data of one template widget to be fetched
// now, outside its refresh period. A page that finds no data cached, or none
// that is still good, asks this way, so it does not wait for the next period.
// It never blocks: with no puller listening, or a full queue, the request is
// dropped and the next period fetches all the same.
func (s *UIService) RequestWidgetData(appID, name string) {
	select {
	case s.widgetData <- widgetKey{appID, name}:
	default:
	}
}

// ---- the data -----------------------------------------------------------------

// templateTextRunes is how much of one text field a card puts on the page;
// the rest is cut off, as the line would cut it off anyway.
const templateTextRunes = 160

// templateFields decodes a payload with its numbers kept as written. ok is
// false for anything but a JSON object.
func templateFields(raw []byte) (m map[string]any, ok bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	m, ok = v.(map[string]any)
	return m, ok
}

// textField reads a text field: a string, or a number as it was written.
// Anything else, null included, counts as absent.
func textField(m map[string]any, key string) string {
	var s string
	switch x := m[key].(type) {
	case string:
		s = x
	case json.Number:
		s = x.String()
	default:
		return ""
	}
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n > templateTextRunes {
		s = string([]rune(s)[:templateTextRunes])
	}
	// Control characters, and the marks that hide what is next to them or
	// turn the writing direction, have no business on a card.
	return strings.Map(func(r rune) rune {
		switch {
		case r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f,
			r >= 0x200b && r <= 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2060 && r <= 0x2064, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
}

// numberField reads a number field: a JSON number, or a string that holds
// one. Anything else counts as absent.
func numberField(m map[string]any, key string) (float64, bool) {
	var f float64
	var err error
	switch x := m[key].(type) {
	case json.Number:
		f, err = x.Float64()
	case string:
		f, err = strconv.ParseFloat(strings.TrimSpace(x), 64)
	default:
		return 0, false
	}
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func objectField(m map[string]any, key string) map[string]any {
	o, _ := m[key].(map[string]any)
	return o
}

func arrayField(m map[string]any, key string) []any {
	a, _ := m[key].([]any)
	return a
}

// stateClass maps a state field to the class its dot, bar or cell carries:
// "" for ok, warn, bad, or "off" for anything else, a missing field
// included: what names no state is not shown as fine.
func stateClass(m map[string]any) string {
	switch s, _ := m["state"].(string); s {
	case "ok":
		return ""
	case "warn":
		return "warn"
	case "bad":
		return "bad"
	}
	return "off"
}

// hasState reports whether an item names a state at all.
func hasState(m map[string]any) bool {
	s, ok := m["state"].(string)
	return ok && s != ""
}

// badgeClass is the class of a metric's badge for its state: the kit's own
// look when it names none of the three.
func badgeClass(m map[string]any) string {
	s, _ := m["state"].(string)
	if s == "ok" || s == "warn" || s == "bad" {
		return s
	}
	return ""
}

// httpSource accepts an address from the data that the page may load an
// image from: an absolute http(s) address and nothing else. A relative path
// would be resolved against Hearth, and the data is not Hearth's to trust.
func httpSource(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	return raw
}

// iconSource accepts the address of the app's icon image: whatever
// app_set_appearance takes, except an address relative to somewhere else.
func iconSource(src string) string {
	switch {
	case strings.HasPrefix(src, "data:image/"), strings.HasPrefix(src, "http://"), strings.HasPrefix(src, "https://"):
		return src
	case strings.HasPrefix(src, "/") && !strings.HasPrefix(src, "//"):
		return src
	}
	return ""
}

// trimNumber writes a number without exponent and without trailing zeros.
func trimNumber(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// classes joins a class name and its modifiers; a modifier that is "" is
// left out, so an ok dot is just "dot".
func classes(base string, mods ...string) string {
	return strings.TrimRight(base+" "+strings.Join(mods, " "), " ")
}

// relativeTime says how long ago at was, the way a card notes it: 刚刚,
// 5分钟前, 3小时前, 2天前, and the date when it is longer ago than that.
func relativeTime(now, at time.Time, loc ...i18n.Locale) string {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	d := now.Sub(at)
	switch {
	case d < time.Minute:
		return i18n.T(l, "template.time.justNow")
	case d < time.Hour:
		return i18n.T(l, "template.time.minAgo", int64(d/time.Minute))
	case d < 24*time.Hour:
		return i18n.T(l, "template.time.hourAgo", int64(d/time.Hour))
	case d < 7*24*time.Hour:
		return i18n.T(l, "template.time.dayAgo", int64(d/(24*time.Hour)))
	}
	if l == i18n.LocaleZH {
		return at.Format("1月2日")
	}
	return at.Format("Jan 2")
}

// ---- the page ------------------------------------------------------------------

// templateView is everything one rendered page depends on: what was asked
// for (size, device, mode), what is known about the app, and the data.
type templateView struct {
	Kind   string
	Size   string // s | m | l | xl
	Phone  bool
	Mode   uikit.Mode
	Locale i18n.Locale

	State string
	Title string // the header title
	Icon  IconMeta
	Meta  string // the header's right-hand note
	Empty string // the one line under the title of an empty or failed page
	// Foot and FootRight are the bottom line's two sides; "" leaves a side
	// out.
	Foot, FootRight string
	// Reload makes the page load itself again after that long.
	Reload time.Duration

	obj     map[string]any // the payload, in the data and stale states
	now     time.Time
	fetched time.Time // when the payload was fetched
	stale   bool
	body    string // under the header, over the foot
}

func (v *templateView) loc() i18n.Locale {
	if v.Locale != "" {
		return v.Locale
	}
	return i18n.DefaultLocale
}

// layout works out the header note, the bottom line and the body of the view
// from its data. Data that holds nothing the card can show leaves it empty,
// with the one line that says what is missing.
func (v *templateView) layout() {
	if v.State != templateStateData && v.State != templateStateStale {
		return
	}
	v.stale = v.State == templateStateStale
	if t := textField(v.obj, "title"); t != "" {
		v.Title = t
	}
	switch v.Kind {
	case TemplateMetric:
		v.layoutMetric()
	case TemplateList:
		v.layoutList()
	case TemplateStatus:
		v.layoutStatus()
	default:
		v.State, v.Empty = templateStateEmpty, i18n.T(v.loc(), "template.err.unknownKind", v.Kind)
	}
	if v.stale && v.State != templateStateEmpty {
		// The failure leads, so that a clipped note still says it.
		v.Meta = i18n.T(v.loc(), "template.stalePrefix", v.Meta)
	}
}

// readNote reads the data's note, the text a card shows at the bottom left.
func (v *templateView) readNote() { v.Foot = textField(v.obj, "note") }

// renderTemplate is the pure function behind every template page: the view
// in, the page out. Every text from the data is escaped on its way.
func renderTemplate(v templateView) []byte {
	device := "desktop"
	if v.Phone {
		device = "phone"
	}
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="` + html.EscapeString(string(v.loc())) + `" data-mode="` + string(v.Mode) + `" data-device="` + device +
		`" data-size="` + v.Size + `" data-kind="` + html.EscapeString(v.Kind) + `"><head><meta charset="utf-8">` +
		`<meta name="viewport" content="width=device-width, initial-scale=1">` +
		`<title>` + html.EscapeString(v.Title) + `</title><style>` + templateCSS(v.Phone) + `</style></head><body>` +
		`<div class="w tp tp-` + v.Size + ` tp-` + html.EscapeString(v.Kind) + `" data-state="` + v.State + `">`)
	switch v.State {
	case templateStateLoading:
		b.WriteString(`<div class="tp-skel" aria-hidden="true"><i></i><i></i><i></i></div>`)
	case templateStateEmpty, templateStateFailed:
		text := i18n.T(v.loc(), "template.empty.noData")
		if v.State == templateStateFailed {
			text = i18n.T(v.loc(), "template.empty.failed")
		}
		b.WriteString(v.header())
		b.WriteString(`<div class="tp-empty"><div class="tp-et">` + text + `</div>`)
		if v.Empty != "" {
			b.WriteString(`<div class="tp-ed">` + html.EscapeString(v.Empty) + `</div>`)
		}
		b.WriteString(`</div>`)
	default:
		b.WriteString(v.header())
		b.WriteString(v.body)
		b.WriteString(v.foot())
	}
	b.WriteString(`</div>`)
	if v.Reload > 0 {
		b.WriteString(`<script>setTimeout(function(){location.reload()},` + strconv.FormatInt(v.Reload.Milliseconds(), 10) + `)</script>`)
	}
	b.WriteString(`</body></html>`)
	return []byte(b.String())
}

// header is the card's header: icon, title and note.
func (v *templateView) header() string {
	var b strings.Builder
	b.WriteString(`<div class="wh">` + v.icon() + `<span class="ttl">` + html.EscapeString(v.Title) + `</span>`)
	if v.Meta != "" {
		b.WriteString(`<span class="` + classes("meta", ifThen(v.stale, "tp-warn")) + `">` + html.EscapeString(v.Meta) + `</span>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// ifThen is s when c, "" otherwise.
func ifThen(c bool, s string) string {
	if c {
		return s
	}
	return ""
}

// icon is what fills the header's small square: the app's emoji, its first
// letter or its image, whichever it has and can be shown here.
func (v *templateView) icon() string {
	switch v.Icon.Type {
	case "emoji":
		if e := v.Icon.Emoji; e != "" && utf8.RuneCountInString(e) <= 8 {
			return `<span class="mini">` + html.EscapeString(e) + `</span>`
		}
	case "glyph":
		if c := v.Icon.Glyph.Char; utf8.RuneCountInString(c) == 1 {
			return `<span class="mini">` + html.EscapeString(c) + `</span>`
		}
	case "image":
		if src := iconSource(v.Icon.Src); src != "" {
			return `<span class="mini"><img src="` + html.EscapeString(src) + `" alt=""></span>`
		}
	}
	return ""
}

// foot is the card's bottom line; it is left out when both sides are empty.
func (v *templateView) foot() string {
	if v.Foot == "" && v.FootRight == "" {
		return ""
	}
	// The left span is there even when empty: it keeps a right side on the right.
	var b strings.Builder
	b.WriteString(`<div class="foot"><span>` + html.EscapeString(v.Foot) + `</span>`)
	if v.FootRight != "" {
		b.WriteString(`<span>` + html.EscapeString(v.FootRight) + `</span>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// The heights the row counts of a card are worked out from, in px. They are
// those of the page's own stylesheet (templateCSS).
const (
	templateHeaderH  = 18 // .wh
	templateFootH    = 22 // .foot: a 16px line over 6px of padding
	templateListGap  = 8  // a list's margin above it
	templateBarH     = 25 // one bar item: a 16px line, 4px, the 5px bar
	templateBarGap   = 10 // between two bar items
	templateBarTop   = 12 // a bar group's margin above it
	templateCellsH   = 47 // the strip of cells with its heading
	templateCellsHXL = 49 // the xl strip of 16px cells with its heading
	templateCellsN   = 48 // how many cells the strip holds
)

// templateInner is the height between a card's padding for the smallest card
// of each size on the five screens the templates are checked on (desktop
// 1440×900, iPad both ways, iPhone both ways), as the home screen's grid
// comes out at them. Whatever fits here fits everywhere; a larger card has
// room to spare.
func templateInner(size string, phone bool) float64 {
	if phone {
		if size == "l" {
			return 283
		}
		return 134
	}
	switch size {
	case "s":
		return 150
	case "m":
		return 146
	default:
		return 322
	}
}

// templateRowH is the height of one list row; the stylesheet shrinks it
// further on cards under 165px, which only leaves more room.
func templateRowH(phone bool) float64 {
	if phone {
		return 30
	}
	return 33
}

// metric ----

// layoutMetric lays out a metric card: a number with its unit, under a label
// and over a caption, a badge beside it, a progress bar and, on the wider
// cards, a few smaller numbers. Whatever the data leaves out is left out.
func (v *templateView) layoutMetric() {
	m := v.obj
	value := textField(m, "value")
	if value == "" {
		v.State, v.Empty = templateStateEmpty, i18n.T(v.loc(), "template.err.noValue")
		return
	}
	v.Meta = relativeTime(v.now, v.fetched, v.loc())
	v.readNote()

	var left strings.Builder
	if s := textField(m, "label"); s != "" {
		left.WriteString(`<div class="tp-k">` + html.EscapeString(s) + `</div>`)
	}
	left.WriteString(`<div class="hero-row"><div class="hero">` + html.EscapeString(value))
	if s := textField(m, "unit"); s != "" {
		left.WriteString(`<small>` + html.EscapeString(s) + `</small>`)
	}
	left.WriteString(`</div>`)
	if b := objectField(m, "badge"); b != nil {
		if s := textField(b, "text"); s != "" {
			left.WriteString(`<span class="` + classes("chip", badgeClass(b)) + `">` + html.EscapeString(s) + `</span>`)
		}
	}
	left.WriteString(`</div>`)
	if s := textField(m, "caption"); s != "" {
		left.WriteString(`<div class="capn">` + html.EscapeString(s) + `</div>`)
	}

	// The bar is a bare track on an s card, where height is short, and has
	// its percentage written out where there is room.
	bar, barSide := "", ""
	if p, ok := numberField(m, "progress"); ok && p >= 0 && p <= 1 {
		pct := strconv.Itoa(percent(p))
		track := `<div class="bar"><b style="width:` + pct + `%"></b></div>`
		bar = `<div class="tp-prog tp-tight">` + track + `</div>`
		barSide = `<div class="tp-prog"><div class="tp-pct">` + pct + `%</div>` + track + `</div>`
	}

	switch v.Size {
	case "s":
		v.body = `<div class="tp-main">` + left.String() + bar + `</div>`
	case "m":
		side := v.metricStats(2)
		if side == "" {
			// With no numbers beside it the bar takes their place; with
			// some, it lies under the caption on the left.
			side, bar = barSide, ""
		}
		if side == "" {
			v.body = `<div class="tp-cols tp-one"><div>` + left.String() + `</div></div>`
		} else {
			v.body = `<div class="tp-cols"><div>` + left.String() + bar + `</div><div>` + side + `</div></div>`
		}
	case "xl":
		stats := v.metricStats(4)
		if stats == "" {
			v.body = `<div class="tp-xlm tp-one"><div class="tp-xlm-a">` + left.String() + barSide + `</div></div>`
		} else {
			v.body = `<div class="tp-xlm"><div class="tp-xlm-a">` + left.String() + barSide + `</div>` + stats + `</div>`
		}
	default:
		stats := v.metricStats(4)
		fill := ""
		if stats == "" {
			fill = " tp-fill"
		}
		v.body = `<div class="tp-main` + fill + `">` + left.String() + barSide + `</div>` + stats
	}
}

// percent writes a share between 0 and 1 as a whole number of percent.
func percent(share float64) int { return int(math.Round(share * 100)) }

// metricStats renders up to n of a metric's smaller numbers as boxes in a
// grid; "" when the data has none that can be shown.
func (v *templateView) metricStats(n int) string {
	var b strings.Builder
	for _, it := range arrayField(v.obj, "stats") {
		if n == 0 {
			break
		}
		o, ok := it.(map[string]any)
		if !ok {
			continue
		}
		value := textField(o, "value")
		if value == "" {
			continue
		}
		n--
		b.WriteString(`<div class="st">`)
		if s := textField(o, "label"); s != "" {
			b.WriteString(`<span>` + html.EscapeString(s) + `</span>`)
		}
		b.WriteString(`<strong>` + html.EscapeString(value))
		if s := textField(o, "unit"); s != "" {
			b.WriteString(`<small>` + html.EscapeString(s) + `</small>`)
		}
		b.WriteString(`</strong></div>`)
	}
	if b.Len() == 0 {
		return ""
	}
	return `<div class="tp-stats">` + b.String() + `</div>`
}

// list ----

// templateItem is one row of a list.
type templateItem struct {
	title, meta, tag, image string
	cls                     string // the class of its dot, "" for ok
	dotted                  bool   // the item names a state
}

// templateItems reads the items of a list, skipping what is no item at all.
// A bare string or number is a title of its own.
func templateItems(arr []any, loc ...i18n.Locale) []templateItem {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	out := []templateItem{}
	for _, it := range arr {
		var o map[string]any
		switch x := it.(type) {
		case map[string]any:
			o = x
		case string:
			o = map[string]any{"title": x}
		case json.Number:
			o = map[string]any{"title": x.String()}
		default:
			continue
		}
		row := templateItem{
			title: textField(o, "title"), meta: textField(o, "meta"), tag: textField(o, "tag"),
			image: httpSource(textField(o, "image")), cls: stateClass(o), dotted: hasState(o),
		}
		// An item without a title is named by what would have been its note.
		if row.title == "" {
			row.title, row.meta = row.meta, ""
		}
		if row.title == "" {
			row.title = i18n.T(l, "template.list.untitled")
		}
		out = append(out, row)
	}
	return out
}

// layoutList lays out a list card: as many rows as the card holds, and a
// bottom line counting the rest. On an l card, a list where the data has
// images is drawn as rows on those images.
func (v *templateView) layoutList() {
	items := templateItems(arrayField(v.obj, "items"), v.loc())
	if len(items) == 0 {
		v.State, v.Empty = templateStateEmpty, i18n.T(v.loc(), "template.err.noItems")
		return
	}
	v.Meta = i18n.T(v.loc(), "template.list.count", len(items))
	v.readNote()

	// Rows carry dots once any item that is shown names a state.
	dotted := func(shown []templateItem) bool {
		for _, it := range shown {
			if it.dotted {
				return true
			}
		}
		return false
	}
	var shown []templateItem
	switch v.Size {
	case "xl":
		images := false
		for _, it := range items {
			images = images || it.image != ""
		}
		if images {
			shown = items[:min(len(items), 6)]
			v.body = imageRowsXL(shown)
		} else {
			rowsPerCol := v.listRows(true)
			if v.Foot == "" && len(items) <= v.listRows(false)*2 {
				rowsPerCol = v.listRows(false)
			}
			cap := min(12, rowsPerCol*2)
			shown = items[:min(len(items), cap)]
			v.body = textRowsXL(shown, dotted(shown))
		}
	case "l":
		images := false
		for _, it := range items {
			images = images || it.image != ""
		}
		cap := 6
		if images {
			cap = 5
			if v.Phone {
				cap = 4
			}
		}
		shown = items[:min(len(items), cap)]
		if images {
			v.body = imageRows(shown)
		} else {
			v.body = textRows(shown, dotted(shown))
		}
	default:
		// Every row fits; or one gives way to the line that counts the rest.
		rows := v.listRows(true)
		if v.Foot == "" && len(items) <= v.listRows(false) {
			rows = v.listRows(false)
		}
		shown = items[:min(len(items), rows)]
		v.body = textRows(shown, dotted(shown))
	}
	if rest := len(items) - len(shown); rest > 0 {
		v.FootRight = i18n.T(v.loc(), "template.list.more", rest)
	}
}

// listRows is how many rows a list of this card holds, with its bottom line
// or without.
func (v *templateView) listRows(foot bool) int {
	h := templateInner(v.Size, v.Phone) - templateHeaderH - templateListGap
	if foot {
		h -= templateFootH
	}
	return max(0, int(h/templateRowH(v.Phone)))
}

// textRows renders list rows as text: a dot when dotted, the title, a tag and
// a note. An item that names no state gets a neutral dot.
func textRows(items []templateItem, dotted bool) string {
	return renderTextRows("tp-list", items, dotted)
}

func textRowsXL(items []templateItem, dotted bool) string {
	return renderTextRows("tp-list tp-list-xl", items, dotted)
}

func renderTextRows(clsName string, items []templateItem, dotted bool) string {
	var b strings.Builder
	b.WriteString(`<div class="` + clsName + `">`)
	for _, it := range items {
		b.WriteString(`<div class="tp-row">`)
		if dotted {
			cls := "off"
			if it.dotted {
				cls = it.cls
			}
			b.WriteString(`<i class="` + classes("dot", cls) + `" aria-hidden="true"></i>`)
		}
		b.WriteString(`<span class="tp-x">` + html.EscapeString(it.title) + `</span>`)
		if it.tag != "" {
			b.WriteString(`<span class="tp-tag">` + html.EscapeString(it.tag) + `</span>`)
		}
		if it.meta != "" {
			b.WriteString(`<span class="tp-m">` + html.EscapeString(it.meta) + `</span>`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// imageRows renders list rows on their image: the title and its note in the
// plate colour over a darkened image, a tag at the right. A row without an
// image of its own shows the darkening alone.
func imageRows(items []templateItem) string {
	return renderImageRows("tp-imgs", items)
}

func imageRowsXL(items []templateItem) string {
	return renderImageRows("tp-imgs tp-imgs-xl", items)
}

func renderImageRows(clsName string, items []templateItem) string {
	var b strings.Builder
	b.WriteString(`<div class="` + clsName + `">`)
	for _, it := range items {
		b.WriteString(`<div class="tp-img">`)
		if it.image != "" {
			b.WriteString(`<img src="` + html.EscapeString(it.image) + `" alt="">`)
		}
		b.WriteString(`<i class="tp-shade" aria-hidden="true"></i><div class="tp-im"><div class="tp-it">` + html.EscapeString(it.title) + `</div>`)
		if it.meta != "" {
			b.WriteString(`<div class="tp-is">` + html.EscapeString(it.meta) + `</div>`)
		}
		b.WriteString(`</div>`)
		if it.tag != "" {
			b.WriteString(`<span class="tp-ig">` + html.EscapeString(it.tag) + `</span>`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// status ----

// templateState is one item of a status card: a bar when it has a value and
// a maximum, a plain row otherwise.
type templateState struct {
	label, cls, unit, detail string
	value, max               float64
	bar                      bool
}

// templateStates reads the items of a status card in the order of the data,
// skipping what is no item or has no label.
func templateStates(arr []any) []templateState {
	out := []templateState{}
	for _, it := range arr {
		o, ok := it.(map[string]any)
		if !ok {
			continue
		}
		st := templateState{label: textField(o, "label"), cls: stateClass(o), unit: textField(o, "unit"), detail: textField(o, "detail")}
		value, hasValue := numberField(o, "value")
		max, hasMax := numberField(o, "max")
		if st.bar = hasValue && hasMax && max > 0 && value >= 0; st.bar {
			st.value, st.max = value, max
		}
		if st.label != "" {
			out = append(out, st)
		}
	}
	return out
}

// stateRank says how far a status item is from fine; what is worst is what a
// card keeps when it runs out of room.
func stateRank(cls string) int {
	switch cls {
	case "bad":
		return 0
	case "warn":
		return 1
	case "off":
		return 2
	}
	return 3
}

// layoutStatus lays out a status card: its bars above its rows and, on an l
// card, a strip with one coloured cell per item. The header counts the items
// that are fine; the bottom line counts the others, and what is left out.
func (v *templateView) layoutStatus() {
	all := templateStates(arrayField(v.obj, "states"))
	total, fine := len(all), 0
	for _, st := range all {
		if st.cls == "" {
			fine++
		}
	}
	if total == 0 {
		v.State, v.Empty = templateStateEmpty, i18n.T(v.loc(), "template.err.noStates")
		return
	}
	v.readNote()
	if fine == total {
		v.Meta = i18n.T(v.loc(), "template.status.allOk")
	} else {
		v.Meta = i18n.T(v.loc(), "template.status.okRatio", fine, total)
	}
	var (
		keep   []bool
		hidden int
	)
	hasFoot := v.Foot != "" || fine != total
	if v.Size == "xl" {
		keep, hidden = v.statusFitXL(all, hasFoot)
		if hidden > 0 && !hasFoot {
			keep, hidden = v.statusFitXL(all, true)
		}
	} else {
		keep, hidden = v.statusFit(all, hasFoot)
		if hidden > 0 && !hasFoot {
			// Room has to be made for the line that says how much is left out.
			keep, hidden = v.statusFit(all, true)
		}
	}

	var barsB strings.Builder
	open := false
	for i, st := range all {
		if !keep[i] || !st.bar {
			continue
		}
		if !open {
			barsCls := "tp-bars"
			if v.Size == "xl" {
				barsCls = "tp-bars tp-xls-bars"
			}
			barsB.WriteString(`<div class="` + barsCls + `">`)
			open = true
		}
		pct := strconv.Itoa(min(100, percent(st.value/st.max)))
		text := trimNumber(st.value) + " / " + trimNumber(st.max)
		if st.unit != "" {
			text += " " + st.unit
		}
		// The percentage is a span of its own: a narrow card leaves it out.
		barsB.WriteString(`<div class="tp-bi"><div class="tp-bh"><span>` + html.EscapeString(st.label) + `</span><b>` +
			html.EscapeString(text) + `<span class="tp-bp"> · ` + pct + `%</span></b></div>` +
			`<div class="bar"><b class="` + st.cls + `" style="width:` + pct + `%"></b></div></div>`)
	}
	if open {
		barsB.WriteString(`</div>`)
	}
	items := []templateItem{}
	for i, st := range all {
		if keep[i] && !st.bar {
			items = append(items, templateItem{title: st.label, meta: st.detail, cls: st.cls, dotted: true})
		}
	}
	rowsHTML := ""
	if len(items) > 0 {
		if v.Size == "xl" {
			rowsHTML = renderTextRows("tp-list tp-xls-list", items, true)
		} else {
			rowsHTML = textRows(items, true)
		}
	}
	var b strings.Builder
	if v.Size == "xl" {
		xlsCls := "tp-xls"
		if barsB.Len() == 0 || rowsHTML == "" {
			xlsCls = "tp-xls tp-one"
		}
		b.WriteString(`<div class="` + xlsCls + `">` + barsB.String() + rowsHTML + `</div>`)
	} else {
		b.WriteString(barsB.String())
		b.WriteString(rowsHTML)
	}
	if v.Size == "l" || v.Size == "xl" {
		b.WriteString(`<div class="tp-cells-wrap"><div class="tp-ch"><span>` + html.EscapeString(i18n.T(v.loc(), "template.status.total", total)) + `</span><span>` +
			html.EscapeString(relativeTime(v.now, v.fetched, v.loc())) + `</span></div><div class="tp-cells">`)
		for _, st := range all[:min(total, templateCellsN)] {
			b.WriteString(`<i class="` + st.cls + `" aria-hidden="true"></i>`)
		}
		b.WriteString(`</div></div>`)
	}
	v.body = b.String()

	if fine != total {
		l := v.loc()
		keys := []string{"bad", "warn", "unknown", "ok"}
		counts := map[string]int{}
		for _, st := range all {
			counts[keys[stateRank(st.cls)]]++
		}
		var parts []string
		for _, k := range []string{"ok", "warn", "bad", "unknown"} {
			if counts[k] > 0 {
				parts = append(parts, i18n.T(l, "template.status.countItem", counts[k], i18n.T(l, "template.status."+k)))
			}
		}
		v.FootRight = strings.Join(parts, " / ")
	}
	if hidden > 0 {
		l := v.loc()
		v.FootRight += ifThen(v.FootRight != "", i18n.T(l, "template.status.hiddenSep")) + i18n.T(l, "template.status.hidden", hidden)
	}
}

// statusFit chooses what a status card shows: everything when it fits, and
// otherwise what is not fine first, worst to best, each item as far as it
// fits with what is chosen already, so a broken service is never the item a
// small card leaves out. Bars come up to what the size takes. What is chosen
// keeps the order of the data, bars above rows.
func (v *templateView) statusFit(all []templateState, foot bool) (keep []bool, hidden int) {
	cells, barsCap := 0.0, 2
	if v.Size == "l" {
		cells, barsCap = templateCellsH, 3
	}
	avail := templateInner(v.Size, v.Phone) - templateHeaderH - cells
	if foot {
		avail -= templateFootH
	}
	rowH := templateRowH(v.Phone)
	nBars, nRows := 0, 0
	fits := func() bool {
		h := 0.0
		if nBars > 0 {
			h += float64(templateBarTop + nBars*templateBarH + (nBars-1)*templateBarGap)
		}
		if nRows > 0 {
			h += float64(templateListGap) + float64(nRows)*rowH
		}
		return h <= avail
	}
	keep = make([]bool, len(all))
	order := make([]int, len(all))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return stateRank(all[order[a]].cls) < stateRank(all[order[b]].cls) })
	for _, i := range order {
		n := &nRows
		if all[i].bar {
			if nBars == barsCap {
				continue
			}
			n = &nBars
		}
		*n++
		if keep[i] = fits(); !keep[i] {
			*n--
		}
	}
	return keep, len(all) - nBars - nRows
}

// statusFitXL chooses bars and rows for the two-column xl status layout: up to
// 3 bars on the left and up to 6 rows on the right, keeping abnormal items
// first and preserving data order within each column.
func (v *templateView) statusFitXL(all []templateState, foot bool) (keep []bool, hidden int) {
	avail := templateInner(v.Size, v.Phone) - templateHeaderH - templateCellsHXL
	if foot {
		avail -= templateFootH
	}
	rowH := templateRowH(v.Phone)
	nBars, nRows := 0, 0
	keep = make([]bool, len(all))
	order := make([]int, len(all))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return stateRank(all[order[a]].cls) < stateRank(all[order[b]].cls) })
	for _, i := range order {
		if all[i].bar {
			if nBars >= 3 {
				continue
			}
			next := float64((nBars+1)*templateBarH + nBars*templateBarGap)
			if next <= avail {
				nBars++
				keep[i] = true
			}
			continue
		}
		if nRows >= 6 {
			continue
		}
		if float64(nRows+1)*rowH <= avail {
			nRows++
			keep[i] = true
		}
	}
	return keep, len(all) - nBars - nRows
}

// ---- the stylesheet -----------------------------------------------------------

// templateCSS is the stylesheet of a template page: the layout rules the kit
// does not have, for the device it is rendered for. Every colour is a token
// of the kit; the page holds no colour of its own.
func templateCSS(phone bool) string {
	if phone {
		return templateCSSPhone + templateCSSCommon + templateCSSShort
	}
	return templateCSSDesktop + templateCSSCommon + templateCSSShort
}

// The padding and the hero size of each size, as the approved samples lay
// them out, and the height of a list row.
const (
	templateCSSDesktop = `.tp-s{--pad:14px;--hero:34px}.tp-m,.tp-l{--pad:16px;--hero:40px}.tp-xl{--pad:20px;--hero:44px}.tp .tp-row{height:33px}`
	templateCSSPhone   = `.tp-s{--pad:12px;--hero:28px}.tp-m{--pad:12px;--hero:32px}.tp-l{--pad:14px;--hero:34px}.tp .tp-row{height:30px}`
)

const templateCSSCommon = `.tp{container-type:size}
.tp .wh{flex:none}
.tp .mini{font-weight:600}
.tp .ttl{flex:0 1 auto;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.tp .wh .meta{flex:none;max-width:45%;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.tp .tp-warn{color:var(--warn)}
.tp .tp-main{display:flex;flex-direction:column;min-width:0;min-height:0;overflow:hidden}
.tp .tp-main.tp-fill{flex:1;justify-content:center}
.tp .tp-k{margin-top:10px;font-size:11px;color:var(--t3);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.tp .hero-row{display:flex;align-items:baseline;gap:8px;margin-top:10px;min-width:0}
.tp .tp-k+.hero-row{margin-top:2px}
.tp .hero{white-space:nowrap}
.tp .hero-row .chip{flex:none}
.tp .chip.ok{color:var(--ok)}
.tp .chip.warn{color:var(--warn)}
.tp .chip.bad{color:var(--bad)}
.tp .capn{font-size:12.5px;margin-top:4px;min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.tp .tp-prog{margin-top:12px}
.tp .tp-prog.tp-tight{margin-top:auto;padding-top:8px}
.tp .tp-pct{margin-bottom:4px;font-size:12px;line-height:16px;color:var(--t2)}
.tp .bar{margin:0}
.tp .bar b.bad{background:var(--bad)}
.tp .tp-cols{display:grid;grid-template-columns:1.15fr 1fr;gap:14px;flex:1;min-height:0;align-items:center}
.tp .tp-cols.tp-one{grid-template-columns:1fr}
.tp .tp-cols>div{min-width:0;overflow:hidden}
.tp .tp-stats{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px;min-width:0}
.tp .tp-stats .st{display:flex;flex-direction:column;gap:2px;min-width:0;padding:7px 9px;border-radius:8px;background:var(--card-2)}
.tp .tp-stats span,.tp .tp-stats strong{white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.tp .tp-stats span{font-size:10.5px;line-height:14px;color:var(--t3)}
.tp .tp-stats strong{font-size:17px;line-height:22px;font-weight:600;letter-spacing:-.02em;color:var(--t1)}
.tp .tp-stats small{font-size:11px;font-weight:500;color:var(--t2);margin-left:1px}
.tp-metric.tp-l .tp-stats{flex:none;margin-top:auto}
.tp .tp-list{display:flex;flex-direction:column;flex:none;min-height:0;overflow:hidden;margin-top:8px}
.tp .tp-row{display:flex;align-items:center;gap:8px;min-width:0;border-top:1px solid var(--line-2);font-size:12.5px}
.tp .tp-row:first-child{border-top:0}
.tp .tp-x{flex:1;min-width:0;color:var(--t1);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.tp .tp-tag,.tp .tp-m{flex:none;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.tp .tp-tag{max-width:36%;padding:1px 6px;border-radius:5px;background:var(--card-2);font-size:10.5px;color:var(--t2)}
.tp .tp-m{max-width:40%;font-size:11px;color:var(--t3)}
.tp .dot{flex:none;width:7px;height:7px;border-radius:50%;background:var(--ok)}
.tp .dot.warn{background:var(--warn-dot)}
.tp .dot.bad{background:var(--bad)}
.tp .dot.off{background:var(--t3);opacity:.45}
.tp .tp-imgs{display:flex;flex-direction:column;flex:1;gap:8px;min-height:0;margin-top:10px}
.tp .tp-img{position:relative;flex:1;min-height:0;display:flex;align-items:center;gap:10px;padding:0 12px;border-radius:9px;overflow:hidden;background:var(--card-2)}
.tp .tp-img img{position:absolute;inset:0;width:100%;height:100%;object-fit:cover}
.tp .tp-shade{position:absolute;inset:0;background:var(--scrim)}
.tp .tp-shade::after{content:"";position:absolute;inset:0;background:var(--scrim)}
[data-mode=night] .tp .tp-shade::after{display:none}
.tp .tp-im{position:relative;flex:1;min-width:0;display:flex;flex-direction:column;gap:2px}
.tp .tp-it,.tp .tp-is{color:var(--plate);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.tp .tp-it{font-size:13px;line-height:18px;font-weight:600}
.tp .tp-is{font-size:11px;line-height:15px;opacity:.78}
.tp .tp-ig{position:relative;flex:none;max-width:30%;padding:2px 7px;border-radius:999px;background:var(--scrim);font-size:10px;line-height:14px;font-weight:500;color:var(--plate);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.tp .tp-bars{display:flex;flex-direction:column;gap:10px;flex:none;margin-top:12px}
.tp .tp-bh{display:flex;justify-content:space-between;gap:8px;margin-bottom:4px;font-size:12px;line-height:16px;color:var(--t2);white-space:nowrap}
.tp .tp-bh span{min-width:0;overflow:hidden;text-overflow:ellipsis}
.tp .tp-bh b{flex:none;font-weight:500;color:var(--t1)}
.tp .tp-cells-wrap{flex:none;margin-top:auto;padding-top:12px}
.tp .tp-ch{display:flex;justify-content:space-between;gap:8px;margin-bottom:7px;font-size:11px;line-height:14px;color:var(--t3);white-space:nowrap;overflow:hidden}
.tp .tp-cells{display:flex;gap:4px;overflow:hidden}
.tp .tp-cells i{flex:1 1 0;max-width:16px;height:14px;border-radius:3.5px;background:var(--ok);opacity:.58}
.tp .tp-cells i.warn{background:var(--warn-dot);opacity:1}
.tp .tp-cells i.bad{background:var(--bad);opacity:1}
.tp .tp-cells i.off{background:var(--t3);opacity:.4}
.tp .foot{flex:none;display:flex;justify-content:space-between;align-items:center;gap:8px;padding-top:6px;line-height:16px;white-space:nowrap}
.tp .foot span{min-width:0;overflow:hidden;text-overflow:ellipsis}
.tp .foot span:last-child{flex:1;text-align:right}
.tp .foot span:first-child{max-width:45%}
.tp .tp-empty{flex:1;min-height:0;display:flex;flex-direction:column;justify-content:center;gap:4px}
.tp .tp-et{font-size:13px;line-height:18px;font-weight:600;color:var(--t1)}
.tp .tp-ed{font-size:11.5px;line-height:16px;color:var(--t2);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.tp .tp-skel{display:flex;flex-direction:column;gap:8px}
.tp .tp-skel i{display:block;height:12px;border-radius:4px;background:var(--card-2)}
.tp .tp-skel i:nth-child(1){width:40%}
.tp .tp-skel i:nth-child(2){width:65%;height:28px}
.tp .tp-skel i:nth-child(3){width:55%}
.tp .tp-xlm{flex:1;min-height:0;display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1.3fr);gap:8px 20px;align-items:center;margin-top:4px}
.tp .tp-xlm.tp-one{grid-template-columns:1fr}
.tp .tp-xlm-a{display:flex;flex-direction:column;min-width:0}
.tp .tp-xlm-a .tp-k,.tp .tp-xlm-a .hero-row{margin-top:0}
.tp .tp-xlm-a .tp-k+.hero-row{margin-top:2px}
.tp-xl .tp-stats{gap:10px}
.tp-xl .tp-stats .st{padding:12px 16px;min-height:78px;justify-content:center}
.tp-xl .tp-stats strong{font-size:28px;line-height:32px}
.tp-xl .tp-stats span{font-size:11.5px;line-height:15px}
.tp .tp-imgs.tp-imgs-xl{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));grid-auto-rows:minmax(0,1fr);gap:8px;margin-top:8px}
.tp .tp-imgs-xl .tp-img{padding:0 16px}
.tp .tp-list.tp-list-xl{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));column-gap:20px;align-content:start}
.tp .tp-list-xl .tp-row:nth-child(-n+2){border-top:0}
.tp .tp-xls{flex:1;min-height:0;display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1.2fr);gap:10px 20px;align-items:stretch;margin-top:4px}
.tp .tp-xls.tp-one{grid-template-columns:1fr}
.tp .tp-bars.tp-xls-bars{justify-content:center;gap:18px;margin-top:0;min-height:0}
.tp .tp-list.tp-xls-list{margin-top:0;justify-content:center}
.tp .tp-xls-list .tp-row{flex:1 1 0;min-height:0}
.tp-xl .tp-cells i{max-width:none;height:16px}`

// templateCSSShort tightens the smallest cards: on one under 165px, the S and
// M of a phone held sideways, rows give up 2px and the label moves closer to
// the header; on one under 180px wide a bar shows no percentage, so that its
// label keeps its room; and on narrower/shorter xl cards, padding and stats
// step down so nothing overflows.
const templateCSSShort = `
@container (max-height:165px){.tp .tp-k{margin-top:6px}.tp .tp-row{height:28px}}
@container (max-width:180px){.tp .tp-bp{display:none}}
@container (min-width:680px){.tp-xl .tp-xlm-a .hero{font-size:52px}}
@container (max-width:580px){.tp-xl{--pad:16px;--hero:38px}.tp .tp-xlm{gap:8px 16px}.tp-xl .tp-stats{gap:8px}.tp-xl .tp-stats .st{padding:9px 12px;min-height:60px}.tp-xl .tp-stats strong{font-size:22px;line-height:26px}.tp .tp-xls{gap:8px 16px}.tp .tp-bars.tp-xls-bars{gap:12px}}`
