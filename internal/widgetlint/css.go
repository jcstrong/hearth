package widgetlint

import (
	"regexp"
	"strconv"
	"strings"
)

// cssScan is a stylesheet seen two ways. src is the text. mask is the same
// text with everything that is not structure blanked out, to the same length
// and with its newlines kept: comments, strings and what stands inside
// url(...). A scan of mask therefore meets only what makes rules and
// declarations: braces, semicolons, colons and names. funcs and strs remember
// where the blanked parts are, for the checks that read them.
type cssScan struct {
	src   string
	mask  string
	funcs []cssFunc
	strs  [][2]int
}

// cssFunc is a url(...) or a var(...) in the stylesheet, with the range of
// what stands between its parentheses.
type cssFunc struct {
	name       string
	start, end int
}

// scanCSS reads a stylesheet into its two views.
func scanCSS(src string) cssScan {
	sc := cssScan{src: src}
	b := []byte(src)
	n := len(src)
	// blank clears a range of the mask; a newline stays, so that lines keep
	// their number.
	blank := func(from, to int) {
		for k := from; k < to; k++ {
			if b[k] != '\n' {
				b[k] = ' '
			}
		}
	}
	i := 0
	for i < n {
		c := src[i]
		switch {
		case c == '/' && i+1 < n && src[i+1] == '*':
			end := n
			if k := strings.Index(src[i+2:], "*/"); k >= 0 {
				end = i + 2 + k + 2
			}
			blank(i, end)
			i = end
		case c == '"' || c == '\'':
			end, closed := skipString(src, i)
			inner := end - 1
			if !closed {
				inner = n
			}
			sc.strs = append(sc.strs, [2]int{i + 1, inner})
			blank(i, end)
			i = end
		case isNameChar(c) && !isDigit(c):
			j := i
			for j < n && isNameChar(src[j]) {
				j++
			}
			word := strings.ToLower(src[i:j])
			if j >= n || src[j] != '(' || word != "url" && word != "var" {
				i = j
				continue
			}
			end, closed := skipParens(src, j)
			inner := end - 1
			if !closed {
				inner = n
			}
			sc.funcs = append(sc.funcs, cssFunc{word, j + 1, inner})
			if word == "url" {
				// What a url holds is no CSS, whatever is written in it.
				blank(j+1, inner)
				i = end
			} else {
				// A var(...) may hold a url(...), so the scan goes on inside.
				i = j + 1
			}
		default:
			i++
		}
	}
	sc.mask = string(b)
	return sc
}

// skipString returns where the string that starts at i ends: the offset after
// its closing quote, or the end of s when there is none (closed is false).
func skipString(s string, i int) (end int, closed bool) {
	q := s[i]
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\\':
			j++
		case q:
			return j + 1, true
		}
	}
	return len(s), false
}

// skipParens returns where the group that opens at i ends: the offset after
// its closing parenthesis, or the end of s when there is none.
func skipParens(s string, i int) (end int, closed bool) {
	depth := 0
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return j + 1, true
			}
		case '"', '\'':
			j, _ = skipString(s, j)
			j--
		case '\\':
			j++
		}
	}
	return len(s), false
}

// opaque is the text between from and to with what no check should read
// taken out: strings, urls and the fallbacks inside var(...). Comments are
// gone already, in the mask.
func (sc cssScan) opaque(from, to int) string {
	b := []byte(sc.mask[from:to])
	for _, f := range sc.funcs {
		if f.name != "var" || f.start >= to || f.end <= from {
			continue
		}
		for k := max(f.start, from) - from; k < min(f.end, to)-from; k++ {
			if b[k] != '\n' {
				b[k] = ' '
			}
		}
	}
	return string(b)
}

// urls lists what the url(...) calls between from and to hold, in order.
func (sc cssScan) urls(from, to int) []string {
	var out []string
	for _, f := range sc.funcs {
		if f.name == "url" && f.start >= from && f.end <= to {
			out = append(out, sc.src[f.start:f.end])
		}
	}
	return out
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// stylesheet lints the CSS in s, which is the file file from offset base on.
// lines are those of the whole file; nil means s is the whole file.
func (l *linter) stylesheet(file, s string, base int, lines []int) {
	if lines == nil {
		lines = lineStarts(s)
	}
	sc := scanCSS(s)
	l.rules(sc, file, 0, len(s), "", false, base, lines)
}

// rules lints what stands between from and to of a stylesheet's text: rules
// with their declarations, and statements of their own such as @import.
// where is the selector of the rule this text is inside, "" at the top.
func (l *linter) rules(sc cssScan, file string, from, to int, where string, qualified bool, base int, lines []int) {
	i := from
	for i < to {
		for i < to && isSpaceByte(sc.mask[i]) {
			i++
		}
		if i >= to {
			return
		}
		end, kind := nextSpecial(sc.mask, i, to)
		if kind != '{' {
			l.statement(sc, file, i, end, where, qualified, base, lines)
			i = end + 1
			continue
		}
		prelude := brief(sc.src[i:end])
		ruleQualified := qualified || isSizeQualified(prelude)
		body := end + 1
		bodyEnd := matchBrace(sc.mask, body, to)
		if strings.IndexByte(sc.mask[body:bodyEnd], '{') >= 0 {
			// At-rules hold rules of their own, and so does a rule under nesting.
			l.rules(sc, file, body, bodyEnd, prelude, ruleQualified, base, lines)
		} else {
			l.declarations(sc, file, body, bodyEnd, prelude, ruleQualified, base, lines)
		}
		i = bodyEnd + 1
	}
}

// statement lints the text from from to end, which ends at a semicolon or at
// the end of its block: an @-rule of its own, or a declaration that stands in
// a block of rules (CSS nesting).
func (l *linter) statement(sc cssScan, file string, from, end int, where string, qualified bool, base int, lines []int) {
	text := sc.mask[from:end]
	if text[0] == '@' {
		l.atRule(sc, file, from, end, base, lines)
		return
	}
	// A declaration outside every rule is no CSS, and does nothing.
	if where == "" {
		return
	}
	if c := indexAtDepth0(text, ':'); c >= 0 {
		l.declaration(sc, file, where, qualified, from, from+c, end, base, lines)
	}
}

// atRule lints an @-rule that stands on its own. Of those only @import loads
// something; @namespace, for one, only names it.
func (l *linter) atRule(sc cssScan, file string, from, end, base int, lines []int) {
	if !strings.HasPrefix(sc.mask[from:end], "@import") {
		return
	}
	var ref string
	if urls := sc.urls(from, end); len(urls) > 0 {
		ref = urls[0]
	} else {
		for _, s := range sc.strs {
			if s[0] >= from && s[1] <= end {
				ref = sc.src[s[0]:s[1]]
				break
			}
		}
	}
	ref = brief(unquote(strings.TrimSpace(ref)))
	if !isExternal(ref) {
		return
	}
	l.add(Finding{Code: CodeExternalResource, File: file, Line: lineAt(lines, base+from),
		Message: l.tr("`@import` 从外部引入了样式表 "+ref, "`@import` loads external stylesheet "+ref),
		FixHint: l.tr(hintStylesheet, hintStylesheetEN)})
}

// declarations lints the declarations between from and to, the block of the
// rule whose selector is where.
func (l *linter) declarations(sc cssScan, file string, from, to int, where string, qualified bool, base int, lines []int) {
	i := from
	for i < to {
		for i < to && isSpaceByte(sc.mask[i]) {
			i++
		}
		end, _ := nextSpecial(sc.mask, i, to)
		if text := sc.mask[i:end]; strings.TrimSpace(text) != "" {
			if c := indexAtDepth0(text, ':'); c >= 0 {
				l.declaration(sc, file, where, qualified, i, i+c, end, base, lines)
			}
		}
		i = end + 1
	}
}

// declaration lints one declaration: the text from from to end, with its
// colon at colon.
func (l *linter) declaration(sc cssScan, file, where string, qualified bool, from, colon, end, base int, lines []int) {
	prop := strings.ToLower(strings.TrimSpace(sc.mask[from:colon]))
	a, b := colon+1, end
	for a < b && isSpaceByte(sc.src[a]) {
		a++
	}
	for b > a && isSpaceByte(sc.src[b-1]) {
		b--
	}
	if prop == "" || a >= b {
		return
	}
	l.value(sc, file, where, qualified, prop, a, b, lineAt(lines, base+from))
}

// value lints the value of one declaration, between a and b, on line.
func (l *linter) value(sc cssScan, file, where string, qualified bool, prop string, a, b, line int) {
	text := strings.TrimSpace(sc.opaque(a, b))
	// !important changes nothing that is checked here.
	if lower := strings.ToLower(text); strings.HasSuffix(lower, "!important") {
		text = strings.TrimSpace(text[:len(text)-len("!important")])
	}
	tokens := strings.Fields(strings.ToLower(text))
	has := func(word string) bool { return contains(tokens, word) }
	named := l.tr("`"+where+"` 的 `"+prop+"`", "`"+prop+"` in `"+where+"`")

	switch prop {
	case "width", "min-width", "inline-size", "min-inline-size":
		if px, ok := pxLength(text); ok {
			if px > float64(l.width) {
				l.add(Finding{Code: CodeOversizeWidth, File: file, Line: line,
					Message: l.tr(
						named+" 是 "+text+"，超过了 "+string(l.size)+" 卡片的画布宽度 "+strconv.Itoa(l.width)+"px",
						named+" is "+text+", exceeding "+string(l.size)+" canvas width "+strconv.Itoa(l.width)+"px",
					),
					FixHint: l.tr(hintOversizeWidth, hintOversizeWidthEN)})
			} else if !qualified && px > float64(l.minWidth) {
				l.add(Finding{Code: CodeOversizeWidth, File: file, Line: line,
					Message: l.tr(
						named+" 是 "+text+"，超过了 "+string(l.minWidthSize)+" 卡片的画布宽度 "+strconv.Itoa(l.minWidth)+"px",
						named+" is "+text+", exceeding "+string(l.minWidthSize)+" canvas width "+strconv.Itoa(l.minWidth)+"px",
					),
					FixHint: l.tr(hintOversizeWidth, hintOversizeWidthEN)})
			}
		}
	case "height", "min-height", "block-size", "min-block-size":
		if px, ok := pxLength(text); ok {
			if px > float64(l.height) {
				l.add(Finding{Code: CodeOversizeHeight, File: file, Line: line,
					Message: l.tr(
						named+" 是 "+text+"，超过了 "+string(l.size)+" 卡片的画布高度 "+strconv.Itoa(l.height)+"px，放不下的部分会被裁掉",
						named+" is "+text+", exceeding "+string(l.size)+" canvas height "+strconv.Itoa(l.height)+"px (overflow will be clipped)",
					),
					FixHint: l.tr(hintOversizeHeight, hintOversizeHeightEN)})
			} else if !qualified && px > float64(l.minHeight) {
				l.add(Finding{Code: CodeOversizeHeight, File: file, Line: line,
					Message: l.tr(
						named+" 是 "+text+"，超过了 "+string(l.minHeightSize)+" 卡片的画布高度 "+strconv.Itoa(l.minHeight)+"px，放不下的部分会被裁掉",
						named+" is "+text+", exceeding "+string(l.minHeightSize)+" canvas height "+strconv.Itoa(l.minHeight)+"px (overflow will be clipped)",
					),
					FixHint: l.tr(hintOversizeHeight, hintOversizeHeightEN)})
			}
		}
	case "overflow", "overflow-x", "overflow-y", "overflow-inline", "overflow-block":
		if l.opt.Preview {
			break
		}
		for _, word := range []string{"auto", "scroll"} {
			if has(word) {
				l.add(Finding{Code: CodeScrollbar, File: file, Line: line,
					Message: l.tr(named+" 是 "+word+"，会出现滚动条", named+" is "+word+", which creates a scrollbar"),
					FixHint: l.tr(hintScrollbar, hintScrollbarEN)})
				break
			}
		}
	case "animation", "animation-iteration-count":
		if has("infinite") {
			l.add(Finding{Code: CodeIdleAnimation, File: file, Line: line,
				Message: l.tr(named+" 带 infinite，动画会一直播放", named+" uses infinite, so animation runs continuously"),
				FixHint: l.tr(hintIdleAnimation, hintIdleAnimationEN)})
		}
	}

	// A colour written out, whatever the property: one that only sits in a
	// custom property is as much one.
	for _, literal := range colourLiterals(sc, a, b) {
		l.colour(file, line, l.tr(named+" 写死了颜色", named+" hardcodes color"), literal)
	}

	// A file from another origin. Inside @font-face it is a font.
	for _, ref := range sc.urls(a, b) {
		if !isExternal(ref) {
			continue
		}
		ref = brief(unquote(strings.TrimSpace(ref)))
		if strings.HasPrefix(where, "@font-face") {
			l.add(Finding{Code: CodeExternalFont, File: file, Line: line,
				Message: l.tr("`@font-face` 的 `"+prop+"` 从外部加载字体 "+ref, "`"+prop+"` in `@font-face` loads external font "+ref),
				FixHint: l.tr(hintFont, hintFontEN)})
			continue
		}
		l.add(Finding{Code: CodeExternalResource, File: file, Line: line,
			Message: l.tr(named+" 从外部加载了资源 "+ref, named+" loads external asset "+ref),
			FixHint: l.tr(hintFile, hintFileEN)})
	}
}

// colour notes a colour written out; what says where, and ends before the
// colour.
func (l *linter) colour(file string, line int, what, literal string) {
	l.add(Finding{Code: CodeHardcodedColor, File: file, Line: line,
		Message: what + " `" + literal + "`", FixHint: l.tr(hintColour, hintColourEN)})
}

// colourStart is how a colour written out begins, as the web's check:hex
// knows them: a hex triplet to octet, rgb()/rgba(), hsl()/hsla(), oklch().
var colourStart = regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b|\brgba?\(|\bhsla?\(|\boklch\(`)

// colourLiterals lists the colours written out in the value between a and b,
// once each and in order. A colour is looked for in the value as the checks
// read it (strings, urls and var(...) taken out) and shown as the source has
// it: a function whole, rgb(1, 2, 3) and not only its name.
func colourLiterals(sc cssScan, a, b int) []string {
	opaque, raw := sc.opaque(a, b), sc.src[a:b]
	var out []string
	seen := map[string]bool{}
	for _, at := range colourStart.FindAllStringIndex(opaque, -1) {
		end := at[1]
		if opaque[end-1] == '(' {
			// To the closing parenthesis, when there is one.
			if close, closed := skipParens(opaque, end-1); closed {
				end = close
			}
		}
		literal := strings.Join(strings.Fields(raw[at[0]:min(end, len(raw))]), " ")
		if literal == "" || seen[literal] {
			continue
		}
		seen[literal] = true
		out = append(out, literal)
	}
	return out
}

func isSizeQualified(prelude string) bool {
	lower := strings.ToLower(strings.TrimSpace(prelude))
	if strings.HasPrefix(lower, "@media") || strings.HasPrefix(lower, "@container") {
		return true
	}
	if strings.Contains(lower, "[data-size") {
		return true
	}
	for _, cls := range []string{".tp-s", ".tp-m", ".tp-l", ".tp-xl"} {
		idx := 0
		for {
			k := strings.Index(lower[idx:], cls)
			if k < 0 {
				break
			}
			after := idx + k + len(cls)
			if after == len(lower) || !isNameChar(lower[after]) {
				return true
			}
			idx = after
		}
	}
	return false
}

// pxLength reads a value that is one length in px and nothing else.
func pxLength(text string) (px float64, ok bool) {
	t := strings.ToLower(strings.TrimSpace(text))
	if !strings.HasSuffix(t, "px") {
		return 0, false
	}
	px, err := strconv.ParseFloat(strings.TrimSpace(t[:len(t)-2]), 64)
	return px, err == nil && px >= 0
}

// isExternal says whether an address leads off the page's package: an
// absolute http(s) address, or one that names a host without a scheme.
func isExternal(ref string) bool {
	ref = strings.TrimSpace(unquote(ref))
	lower := strings.ToLower(ref)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(ref, "//")
}

// isLocal says whether an address is to a file of the page's own package: a
// relative path, with no scheme and no host.
func isLocal(ref string) bool {
	ref = strings.TrimSpace(unquote(ref))
	if ref == "" || isExternal(ref) || strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "#") {
		return false
	}
	if i := strings.IndexByte(ref, ':'); i >= 0 && !strings.ContainsAny(ref[:i], "/?#") {
		return false // a scheme: data:, blob:, javascript:, ...
	}
	return true
}

// unquote strips the quotes around a token, when it has them.
func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// nextSpecial returns where the text from from ends: at the semicolon or the
// opening brace that stands outside parentheses and brackets, or at to.
func nextSpecial(mask string, from, to int) (end int, kind byte) {
	depth := 0
	for i := from; i < to; i++ {
		switch mask[i] {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case ';':
			if depth <= 0 {
				return i, ';'
			}
		case '{':
			if depth <= 0 {
				return i, '{'
			}
		}
	}
	return to, 0
}

// matchBrace returns where the block that opens just before from ends, at to
// when it never does.
func matchBrace(mask string, from, to int) int {
	depth := 1
	for i := from; i < to; i++ {
		switch mask[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return to
}

// indexAtDepth0 returns where c stands in s outside parentheses and brackets,
// -1 when it does not.
func indexAtDepth0(s string, c byte) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case c:
			if depth <= 0 {
				return i
			}
		}
	}
	return -1
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
