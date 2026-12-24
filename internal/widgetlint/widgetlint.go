// Package widgetlint checks the pages Hearth hosts for widgets: their styles,
// what they load from elsewhere and how they are sized. It only reads. What
// it finds is advice to whoever made the page, an agent as a rule, and comes
// back as warnings; the limits that refuse a page are static's, not here.
//
// Everything is a pure function of the page's files. The scans are tolerant:
// text they cannot make sense of is skipped, never reported. Where a check
// cannot be sure it says nothing, so that no finding sends anyone after
// something that is not wrong.
package widgetlint

import (
	"strings"

	"github.com/jcstrong/hearth/internal/uikit"
)

// The codes a finding can have. Agents read them in the warnings of
// widget_set and in `hearth agent-docs`; the settings page shows the message
// and the hint of each finding.
const (
	// CodeHardcodedColor: a colour written out where a token of the kit
	// belongs, so the page does not follow the theme.
	CodeHardcodedColor = "hardcoded_color"
	// CodeOversizeWidth: a fixed width past the logical canvas.
	CodeOversizeWidth = "oversize_width"
	// CodeOversizeHeight: a fixed height past the logical canvas, which the
	// card cuts off.
	CodeOversizeHeight = "oversize_height"
	// CodeScrollbar: overflow that lets an element scroll inside the card.
	CodeScrollbar = "scrollbar"
	// CodeExternalFont: a font file loaded from another origin.
	CodeExternalFont = "external_font"
	// CodeExternalResource: a stylesheet, a script or a file loaded from
	// another origin.
	CodeExternalResource = "external_resource"
	// CodeIdleAnimation: an animation that never stops.
	CodeIdleAnimation = "idle_animation"
	// CodeCardInteractive: an interactive control inside a home-screen card,
	// which is non-interactive because the outer frame sets pointer-events: none.
	CodeCardInteractive = "card_interactive"
)

// Codes lists every code, in the order the agent docs describe them.
var Codes = []string{
	CodeHardcodedColor, CodeOversizeWidth, CodeOversizeHeight, CodeScrollbar,
	CodeExternalFont, CodeExternalResource, CodeIdleAnimation, CodeCardInteractive,
}

// Finding is one thing a page gets wrong: where, what, and how to put it
// right. Message and FixHint are written for the page's author and are shown
// as they are.
type Finding struct {
	Code    string `json:"code"`
	File    string `json:"file"`
	Line    int    `json:"line"` // 1-based
	Message string `json:"message"`
	FixHint string `json:"fix_hint"`
}

// MaxFindings bounds the list for a page that gets everything wrong. What
// comes after is left out; the first many are what the author fixes first.
const MaxFindings = 200

// Options is what a check depends on besides the page itself.
type Options struct {
	// Sizes are the sizes the widget is declared for. The page is judged
	// against the largest of them: what fits the largest card may still be
	// too big for a smaller one, but that only a browser can tell. None means
	// xl, the widest canvas there is.
	Sizes []uikit.Size
	// Preview marks a preview-only page: scrollbars (overflow: auto/scroll)
	// are allowed, and the canvas defaults to 420x712 (or 1160x720 when
	// PreviewOrientation is "landscape").
	Preview            bool
	PreviewOrientation string
	// Read returns a file of the page's package by name, "/"-separated from
	// the package root. With nil, the entry page alone is checked and the
	// stylesheets it links in its own package are not followed.
	Read func(name string) ([]byte, bool)
	// Lang selects the language for finding messages and fix hints ("zh-CN" or "en").
	// Empty defaults to "zh-CN".
	Lang string
}

// The logical canvas is the card as the samples were drawn: a cell of 100px
// and a gap of 12px. A page is laid out for it, and Hearth scales it with
// the card it lands on.
const (
	CanvasCell = 100
	CanvasGap  = 12
)

// Canvas returns the logical canvas of a size, width and height in px. A size
// that names no card (icon, or none) gets xl's.
func Canvas(size uikit.Size) (width, height int) {
	if !size.Valid() || size == uikit.SizeIcon {
		size = uikit.SizeXL
	}
	cols, rows := uikit.Dims(size, false)
	return cols*CanvasCell + (cols-1)*CanvasGap, rows*CanvasCell + (rows-1)*CanvasGap
}

// canvas is the canvas a page is judged against: that of the largest size
// the widget is declared for, or xl when it names none, or the preview frame
// when Preview is true.
func (o Options) canvas() (size uikit.Size, width, height int) {
	if o.Preview {
		if o.PreviewOrientation == "landscape" {
			return uikit.Size("preview"), 1160, 720
		}
		return uikit.Size("preview"), 420, 712
	}
	size = uikit.SizeXL
	area := 0
	for _, sz := range o.Sizes {
		if !sz.Valid() || sz == uikit.SizeIcon {
			continue
		}
		w, h := Canvas(sz)
		if w*h > area {
			size, width, height, area = sz, w, h, w*h
		}
	}
	if area == 0 {
		width, height = Canvas(size)
	}
	return size, width, height
}

// minCanvas returns the smallest declared width and height across o.Sizes
// (each tracked independently, since e.g. m is 436×212 while l is 436×436).
// When Preview is true or no valid card size is declared, it falls back to
// o.canvas().
func (o Options) minCanvas() (minWSize uikit.Size, minW int, minHSize uikit.Size, minH int) {
	if o.Preview {
		sz, w, h := o.canvas()
		return sz, w, sz, h
	}
	for _, sz := range o.Sizes {
		if !sz.Valid() || sz == uikit.SizeIcon {
			continue
		}
		w, h := Canvas(sz)
		if minW == 0 || w < minW {
			minWSize, minW = sz, w
		}
		if minH == 0 || h < minH {
			minHSize, minH = sz, h
		}
	}
	if minW == 0 {
		sz, w, h := o.canvas()
		return sz, w, sz, h
	}
	return minWSize, minW, minHSize, minH
}

// HTML checks the page in the file name, the entry of a widget's package:
// its style elements, the style and colour attributes of its tags, what its
// link and script tags load, and the stylesheets of its own package that it
// links. The findings come in the order the page is read.
func HTML(name string, src []byte, opt Options) []Finding {
	l := newLinter(opt)
	l.html(name, src)
	return l.findings
}

// CSS checks one stylesheet.
func CSS(name string, src []byte, opt Options) []Finding {
	l := newLinter(opt)
	l.seen[name] = true
	l.stylesheet(name, string(src), 0, nil)
	return l.findings
}

// linter is one check at work: its options, the canvas it judges against and
// what it has found so far.
type linter struct {
	opt           Options
	size          uikit.Size
	width         int
	height        int
	minWidthSize  uikit.Size
	minWidth      int
	minHeightSize uikit.Size
	minHeight     int
	findings      []Finding
	// seen holds the files already checked, so that links in a circle end.
	seen map[string]bool
}

func newLinter(opt Options) *linter {
	size, width, height := opt.canvas()
	minWSz, minW, minHSz, minH := opt.minCanvas()
	return &linter{
		opt:           opt,
		size:          size,
		width:         width,
		height:        height,
		minWidthSize:  minWSz,
		minWidth:      minW,
		minHeightSize: minHSz,
		minHeight:     minH,
		seen:          map[string]bool{},
	}
}

func (l *linter) isEN() bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(l.opt.Lang)), "en")
}

func (l *linter) tr(zh, en string) string {
	if l.isEN() {
		return en
	}
	return zh
}

// add notes a finding unless the list is full.
func (l *linter) add(f Finding) {
	if len(l.findings) >= MaxFindings {
		return
	}
	l.findings = append(l.findings, f)
}

// isSpaceByte is the whitespace a scanner skips.
func isSpaceByte(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\f':
		return true
	}
	return false
}

// isNameChar is what a tag name, an attribute name and a CSS identifier are
// made of; bytes above 7F are letters of some alphabet or other.
func isNameChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c >= 0x80:
		return true
	}
	return false
}

// lineStarts lists where each line of s begins.
func lineStarts(s string) []int {
	starts := []int{0}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// lineAt says, 1-based, which line of s the offset is on.
func lineAt(starts []int, off int) int {
	lo, hi := 0, len(starts)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if starts[mid] <= off {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo + 1
}

// brief is text as a message can hold it: on one line, and no longer than
// 80 characters.
func brief(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return s
}
