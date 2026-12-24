package widgetlint

import (
	"html"
	"net/netip"
	"net/url"
	"path"
	"strings"
)

// maxLinked is how many stylesheets of its own package a page may link before
// the check stops following them.
const maxLinked = 10

// svgColours are the attributes of SVG that are colours. They are CSS values
// written as attributes, and a colour in one is as hard-coded as any.
var svgColours = map[string]bool{"fill": true, "stroke": true, "stop-color": true, "flood-color": true, "lighting-color": true}

// attr is one attribute of a tag: its name in lower case, its value with its
// entities decoded, and where the value starts (the end of the text when it
// has none).
type attr struct {
	name  string
	value string
	at    int
}

// html lints the page in the file name: its style elements, the style and
// colour attributes of its tags, what its link and script tags load, and the
// stylesheets of its own package that it links.
func (l *linter) html(name string, src []byte) {
	s := string(src)
	l.seen[name] = true
	lines := lineStarts(s)
	linked, inSVG := 0, 0
	i := 0
	for i < len(s) {
		if s[i] != '<' {
			k := strings.IndexByte(s[i:], '<')
			if k < 0 {
				return
			}
			i += k
		}
		rest := s[i:]
		switch {
		case strings.HasPrefix(rest, "<!--"):
			k := strings.Index(rest[4:], "-->")
			if k < 0 {
				return
			}
			i += 4 + k + 3
		case strings.HasPrefix(rest, "</"):
			if isCloseTag(rest, "svg") && inSVG > 0 {
				inSVG--
			}
			i = afterClose(s, i)
		case strings.HasPrefix(rest, "<!"), strings.HasPrefix(rest, "<?"):
			i = afterClose(s, i)
		default:
			if i+1 >= len(s) || !isLetter(s[i+1]) {
				i++ // a "<" in text
				continue
			}
			tag, attrs, selfClosing, next := readTag(s, i)
			l.interactiveTag(name, tag, attrs, i, lines)
			switch tag {
			case "style":
				// What stands in a style element is a stylesheet.
				if !selfClosing {
					end := closeTag(s, next, tag)
					l.stylesheet(name, s[next:end], next, lines)
					i = afterClose(s, end)
					continue
				}
			case "script", "textarea", "title":
				// Their content is not markup, and is not looked at: a colour
				// in a script is a string among others, not a rule.
				if tag == "script" {
					l.scriptTag(name, attrs, lines)
				}
				if !selfClosing {
					i = afterClose(s, closeTag(s, next, tag))
					continue
				}
			case "svg":
				if !selfClosing {
					inSVG++
				}
			}
			if tag == "link" && linked < maxLinked {
				linked += l.linkTag(name, attrs, lines)
			}
			if tag == "img" {
				l.imgTag(name, attrs, lines)
			}
			l.tag(name, tag, attrs, inSVG > 0, lines)
			i = next
		}
	}
}

// readTag reads the start tag at i, which is its "<". It returns the tag's
// name in lower case, its attributes, whether it closes itself, and the
// offset after its ">".
func readTag(s string, i int) (name string, attrs []attr, selfClosing bool, next int) {
	j := i + 1
	for j < len(s) && isNameChar(s[j]) {
		j++
	}
	name = strings.ToLower(s[i+1 : j])
	for {
		for j < len(s) && isSpaceByte(s[j]) {
			j++
		}
		if j >= len(s) {
			return name, attrs, false, len(s)
		}
		if s[j] == '>' {
			return name, attrs, false, j + 1
		}
		if s[j] == '/' {
			// A "/" right before ">" closes the tag; any other is nothing.
			k := j + 1
			for k < len(s) && isSpaceByte(s[k]) {
				k++
			}
			if k < len(s) && s[k] == '>' {
				return name, attrs, true, k + 1
			}
			j++
			continue
		}
		a := j
		for j < len(s) && !isSpaceByte(s[j]) && s[j] != '=' && s[j] != '>' && s[j] != '/' {
			j++
		}
		an := strings.ToLower(s[a:j])
		k := j
		for k < len(s) && isSpaceByte(s[k]) {
			k++
		}
		at, val := len(s), ""
		if k < len(s) && s[k] == '=' {
			k++
			for k < len(s) && isSpaceByte(s[k]) {
				k++
			}
			end := k
			if k < len(s) && (s[k] == '"' || s[k] == '\'') {
				end, _ = skipString(s, k)
				val, at = s[k+1:max(k+1, end-1)], k+1
			} else {
				for end < len(s) && !isSpaceByte(s[end]) && s[end] != '>' {
					end++
				}
				val, at = s[k:end], k
			}
			j = end
		}
		if an != "" {
			attrs = append(attrs, attr{an, html.UnescapeString(val), at})
		}
	}
}

// closeTag returns where the element that starts at from is closed, the "<"
// of its end tag; the end of s when there is none.
func closeTag(s string, from int, name string) int {
	for i := from; i < len(s); i++ {
		if s[i] == '<' && isCloseTag(s[i:], name) {
			return i
		}
	}
	return len(s)
}

// isCloseTag says whether s begins with the end tag of name.
func isCloseTag(s, name string) bool {
	if !strings.HasPrefix(s, "</") || len(s) < 2+len(name) || !strings.EqualFold(s[2:2+len(name)], name) {
		return false
	}
	if len(s) == 2+len(name) {
		return true
	}
	c := s[2+len(name)]
	return isSpaceByte(c) || c == '>' || c == '/'
}

// afterClose returns the offset after the ">" that ends the tag or comment
// starting at i.
func afterClose(s string, i int) int {
	if k := strings.IndexByte(s[i:], '>'); k >= 0 {
		return i + k + 1
	}
	return len(s)
}

// tag lints what one start tag carries: its style attribute, and the colour
// attributes of SVG.
func (l *linter) tag(file, tag string, attrs []attr, inSVG bool, lines []int) {
	el := ""
	for _, a := range attrs {
		if a.name != "style" && !(inSVG && svgColours[a.name]) {
			continue
		}
		sc := scanCSS(a.value)
		if el == "" {
			el = element(tag, attrs)
		}
		if a.name == "style" {
			l.declarations(sc, file, 0, len(a.value), el, false, a.at, lines)
			continue
		}
		for _, literal := range colourLiterals(sc, 0, len(a.value)) {
			l.colour(file, lineAt(lines, a.at), l.tr(el+" 的 `"+a.name+"` 写死了颜色", "`"+a.name+"` on "+el+" hardcodes color"), literal)
		}
	}
}

var interactiveTags = map[string]bool{
	"button":   true,
	"input":    true,
	"select":   true,
	"textarea": true,
	"form":     true,
}

func (l *linter) interactiveTag(file, tag string, attrs []attr, at int, lines []int) {
	if l.opt.Preview || !interactiveTags[tag] {
		return
	}
	l.add(Finding{
		Code:    CodeCardInteractive,
		File:    file,
		Line:    lineAt(lines, at),
		Message: l.tr(element(tag, attrs)+" 是交互控件，主屏卡片不可点击", element(tag, attrs)+" is an interactive control; home cards are not clickable"),
		FixHint: l.tr(hintCardInteractive, hintCardInteractiveEN),
	})
}

func (l *linter) imgTag(file string, attrs []attr, lines []int) {
	a, ok := findAttr(attrs, "src")
	if !ok {
		return
	}
	if reason, blocked := blockedImgSrc(a.value, l.isEN()); blocked {
		l.add(Finding{
			Code:    CodeExternalResource,
			File:    file,
			Line:    lineAt(lines, a.at),
			Message: "`<img>` " + reason + " " + brief(a.value),
			FixHint: l.tr(hintImgSrc, hintImgSrcEN),
		})
	}
}

func blockedImgSrc(raw string, en bool) (string, bool) {
	ref := strings.TrimSpace(unquote(raw))
	if ref == "" {
		return "", false
	}
	lower := strings.ToLower(ref)
	if strings.HasPrefix(lower, "http://") {
		if en {
			return "uses plain http:// image URL", true
		}
		return "使用了明文 http:// 图片地址", true
	}
	parseTarget := ""
	switch {
	case strings.HasPrefix(lower, "https://"):
		parseTarget = ref
	case strings.HasPrefix(ref, "//"):
		parseTarget = "https:" + ref
	default:
		return "", false
	}
	u, err := url.Parse(parseTarget)
	if err != nil {
		return "", false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		if en {
			return "points to a local or private network image URL", true
		}
		return "指向本机或内网图片地址", true
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsUnspecified() {
			if en {
				return "points to a local or private network image URL", true
			}
			return "指向本机或内网图片地址", true
		}
	}
	return "", false
}

// scriptTag lints a script tag: one that loads its script from another origin.
func (l *linter) scriptTag(file string, attrs []attr, lines []int) {
	a, ok := findAttr(attrs, "src")
	if !ok || !isExternal(a.value) {
		return
	}
	l.add(Finding{Code: CodeExternalResource, File: file, Line: lineAt(lines, a.at),
		Message: l.tr("`<script>` 从外部引入了脚本 "+brief(a.value), "`<script>` loads external script "+brief(a.value)),
		FixHint: l.tr(hintScript, hintScriptEN)})
}

// linkTag lints a link tag: what it loads from another origin, and the
// stylesheets of the page's own package, which it follows. It returns how
// many stylesheets it followed.
func (l *linter) linkTag(file string, attrs []attr, lines []int) int {
	href, ok := findAttr(attrs, "href")
	if !ok {
		return 0
	}
	rel := strings.Fields(strings.ToLower(attrValue(attrs, "rel")))
	as := strings.ToLower(attrValue(attrs, "as"))
	if isExternal(href.value) {
		ref := brief(href.value)
		f := Finding{Code: CodeExternalResource, File: file, Line: lineAt(lines, href.at)}
		switch {
		case as == "font":
			f.Code = CodeExternalFont
			f.Message = l.tr("`<link>` 从外部加载字体 "+ref, "`<link>` loads external font "+ref)
			f.FixHint = l.tr(hintFont, hintFontEN)
		case contains(rel, "stylesheet") || as == "style":
			f.Message = l.tr("`<link>` 从外部引入了样式表 "+ref, "`<link>` loads external stylesheet "+ref)
			f.FixHint = l.tr(hintStylesheet, hintStylesheetEN)
		default:
			f.Message = l.tr("`<link>` 从外部加载了资源 "+ref, "`<link>` loads external asset "+ref)
			f.FixHint = l.tr(hintFile, hintFileEN)
		}
		l.add(f)
		return 0
	}
	if !contains(rel, "stylesheet") || !isLocal(href.value) || l.opt.Read == nil {
		return 0
	}
	// A stylesheet of the page's own package, by the entry's side.
	target := path.Clean(path.Join(path.Dir(file), stripRef(href.value)))
	if strings.HasPrefix(target, "../") || l.seen[target] {
		return 0
	}
	data, ok := l.opt.Read(target)
	if !ok {
		return 0
	}
	l.seen[target] = true
	l.stylesheet(target, string(data), 0, nil)
	return 1
}

// element names a tag the way its source shows it: the tag with its id or
// its first class, <div class="hero"> or <span>.
func element(tag string, attrs []attr) string {
	if id, ok := findAttr(attrs, "id"); ok && id.value != "" {
		return "<" + tag + " id=\"" + html.EscapeString(id.value) + "\">"
	}
	if class, ok := findAttr(attrs, "class"); ok {
		if c := strings.Fields(class.value); len(c) > 0 {
			return "<" + tag + " class=\"" + html.EscapeString(c[0]) + "\">"
		}
	}
	return "<" + tag + ">"
}

func findAttr(attrs []attr, name string) (attr, bool) {
	for _, a := range attrs {
		if a.name == name {
			return a, true
		}
	}
	return attr{}, false
}

func attrValue(attrs []attr, name string) string {
	a, _ := findAttr(attrs, name)
	return a.value
}

// stripRef cuts an address at its query and its fragment.
func stripRef(ref string) string {
	if i := strings.IndexAny(ref, "?#"); i >= 0 {
		return ref[:i]
	}
	return ref
}

func isLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}
