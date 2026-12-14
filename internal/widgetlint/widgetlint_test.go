package widgetlint

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/uikit"
)

// found is what one finding of a case must look like: every field that is
// set here has to be the finding's.
type found struct {
	code    string
	file    string
	line    int
	message string // a part of the message
	hint    string // a part of the fix hint; every finding must have one
}

// lintCase is one page (or one stylesheet) and what the check says about it.
type lintCase struct {
	name  string
	sizes []uikit.Size
	// html is a page; css stands in for one stylesheet of its own.
	html, css string
	files     map[string]string // the other files of the page's package
	want      []found           // in the order the page is read
}

func TestCanvas(t *testing.T) {
	for _, tc := range []struct {
		size uikit.Size
		w, h int
		note string
	}{
		{uikit.SizeS, 212, 212, "2 × 2 cells"},
		{uikit.SizeM, 436, 212, "4 × 2 cells"},
		{uikit.SizeL, 436, 436, "4 × 4 cells"},
		{uikit.SizeXL, 660, 436, "6 × 4 cells"},
		{uikit.SizeIcon, 660, 436, "no card: the widest canvas"},
		{uikit.Size(""), 660, 436, "no size: the widest canvas"},
	} {
		if w, h := Canvas(tc.size); w != tc.w || h != tc.h {
			t.Errorf("Canvas(%q) = %d×%d, want %d×%d (%s)", tc.size, w, h, tc.w, tc.h, tc.note)
		}
	}
}

func TestLint(t *testing.T) {
	cases := []lintCase{
		// ---- colours written out ----------------------------------------
		{name: "colour/hex short", html: `<style>.a{color:#fff}</style>`,
			want: []found{{CodeHardcodedColor, "", 1, "`.a` 的 `color` 写死了颜色 `#fff`", "var(--t1)"}}},
		{name: "colour/hex long", html: `<style>.a{color:#FF6600}</style>`,
			want: []found{{CodeHardcodedColor, "", 1, "`.a` 的 `color` 写死了颜色 `#FF6600`", ""}}},
		{name: "colour/rgb", css: `.a{color:rgb(1, 2, 3)}`,
			want: []found{{CodeHardcodedColor, "", 1, "写死了颜色 `rgb(1, 2, 3)`", ""}}},
		{name: "colour/rgba", css: `.a{background:rgba(0,0,0,.5)}`,
			want: []found{{CodeHardcodedColor, "", 1, "写死了颜色 `rgba(0,0,0,.5)`", "var(--scrim)"}}},
		{name: "colour/hsl", css: `.a{color:hsl(120 50% 50%)}`,
			want: []found{{CodeHardcodedColor, "", 1, "`hsl(120 50% 50%)`", ""}}},
		{name: "colour/hsla", css: `.a{color:hsla(0,100%,50%,0.3)}`,
			want: []found{{CodeHardcodedColor, "", 1, "`hsla(0,100%,50%,0.3)`", ""}}},
		{name: "colour/oklch", css: `.a{color:oklch(0.7 0.1 200)}`,
			want: []found{{CodeHardcodedColor, "", 1, "`oklch(0.7 0.1 200)`", ""}}},
		{name: "colour/around a variable", css: `.a{color:rgba(var(--x),.5)}`,
			want: []found{{CodeHardcodedColor, "", 1, "写死了颜色 `rgba(var(--x),.5)`", ""}}},
		{name: "colour/a function across lines", css: ".a{color:rgb(1,\n 2, 3)}",
			want: []found{{CodeHardcodedColor, "", 1, "`rgb(1, 2, 3)`", ""}}},
		{name: "colour/custom property", css: `:root{--brand:#ff6600}`,
			want: []found{{CodeHardcodedColor, "", 1, "`:root` 的 `--brand` 写死了颜色 `#ff6600`", ""}}},
		{name: "colour/inline style", html: `<div style="color:#fff">x</div>`,
			want: []found{{CodeHardcodedColor, "", 1, "`<div>` 的 `color` 写死了颜色 `#fff`", ""}}},
		{name: "colour/inline style with a class", html: `<div class="hero big" id="" style="background:#ff6600">x</div>`,
			want: []found{{CodeHardcodedColor, "", 1, "`<div class=\"hero\">` 的 `background` 写死了颜色 `#ff6600`", ""}}},
		{name: "colour/inline style by id", html: `<p id="note" style="color:#000"></p>`,
			want: []found{{CodeHardcodedColor, "", 1, "`<p id=\"note\">` 的 `color` 写死了颜色 `#000`", ""}}},
		{name: "colour/svg attributes", html: `<svg viewBox="0 0 10 10"><path fill="#fff" stroke="rgb(1,2,3)"/></svg>`,
			want: []found{
				{CodeHardcodedColor, "", 1, "<path> 的 `fill` 写死了颜色 `#fff`", ""},
				{CodeHardcodedColor, "", 1, "<path> 的 `stroke` 写死了颜色 `rgb(1,2,3)`", ""},
			}},
		{name: "colour/in a media query", css: "@media (min-width: 600px) and (max-height: 400px) {\n  .a b,\n  .c { color: #fff }\n}",
			want: []found{{CodeHardcodedColor, "", 3, "`.a b, .c` 的 `color` 写死了颜色 `#fff`", ""}}},
		{name: "colour/under nesting", css: `.a{color:#fff;&:hover{color:#000}}`,
			want: []found{
				{CodeHardcodedColor, "", 1, "`.a` 的 `color` 写死了颜色 `#fff`", ""},
				{CodeHardcodedColor, "", 1, "`&:hover` 的 `color` 写死了颜色 `#000`", ""},
			}},
		{name: "colour/in keyframes", css: "@keyframes blink{\n from{opacity:1}\n to{color:#fff}\n}",
			want: []found{{CodeHardcodedColor, "", 3, "`to` 的 `color` 写死了颜色 `#fff`", ""}}},
		{name: "colour/lines of a style element", html: "<!doctype html>\n<html>\n<head>\n<style>\n.hero {\n  color: #fff;\n}\n</style>\n</head>\n<body></body>\n</html>\n",
			want: []found{{CodeHardcodedColor, "", 6, "`.hero` 的 `color` 写死了颜色 `#fff`", ""}}},
		{name: "colour/with !important", css: `.a{color:#fff !important}`,
			want: []found{{CodeHardcodedColor, "", 1, "`#fff`", ""}}},
		{name: "colour/after a comment", css: ".a{/* not #123 but */color:#fff}",
			want: []found{{CodeHardcodedColor, "", 1, "写死了颜色 `#fff`", ""}}},
		{name: "colour/two in one value", css: `.a{background:linear-gradient(#fff,#000)}`,
			want: []found{{CodeHardcodedColor, "", 1, "`#fff`", ""}, {CodeHardcodedColor, "", 1, "`#000`", ""}}},
		{name: "colour/the same twice in one declaration", css: `.a{box-shadow:0 0 0 1px #fff,0 0 0 2px #fff}`,
			want: []found{{CodeHardcodedColor, "", 1, "`#fff`", ""}}},
		{name: "colour/upper-case markup", html: `<STYLE>.A{COLOR:#FFF}</STYLE>`,
			want: []found{{CodeHardcodedColor, "", 1, "`.A` 的 `color` 写死了颜色 `#FFF`", ""}}},
		{name: "colour/crlf lines", html: "<style>\r\n.a{\r\ncolor:#fff\r\n}\r\n</style>",
			want: []found{{CodeHardcodedColor, "", 3, "`#fff`", ""}}},
		{name: "colour/attribute with a > in its value", html: `<div title="a > b" style="color:#fff">x</div>`,
			want: []found{{CodeHardcodedColor, "", 1, "`<div>` 的 `color` 写死了颜色 `#fff`", ""}}},
		{name: "colour/unterminated comment", css: ".a{color:#fff}/* gone",
			want: []found{{CodeHardcodedColor, "", 1, "`#fff`", ""}}},
		{name: "colour/unterminated style element", html: `<style>.a{color:#fff}`,
			want: []found{{CodeHardcodedColor, "", 1, "`#fff`", ""}}},

		// ---- colours that are none --------------------------------------
		{name: "colour/token", css: `.a{color:var(--t1);background:var(--card-2)}`},
		{name: "colour/fallback of var", css: `.a{color:var(--x,#fff)}`},
		{name: "colour/transparent and currentColor", css: `.a{background:transparent;border:1px solid currentColor;color:inherit}`},
		{name: "colour/in a string", css: `.a{content:"#fff";font-family:"Inter"}`},
		{name: "colour/in a data address", css: `.a{background:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg'%3E%3Cpath fill='#f00'/%3E%3C/svg%3E") no-repeat}`},
		{name: "colour/an id selector", css: `#abc{color:var(--t1)} #fff:hover .x{color:var(--t2)}`},
		{name: "colour/a named colour is not in the rule", css: `.a{color:white;background:black}`},
		{name: "colour/in a script", html: `<script>document.body.innerHTML='<div style="color:#fff">x</div>';var a="#abc";</script><style>.b{color:var(--t1)}</style>`},
		{name: "colour/in a comment", html: `<!-- <div style="color:#fff"></div> -->`},
		{name: "colour/in a textarea", html: `<textarea>.a{color:#fff}</textarea>`,
			want: []found{{CodeCardInteractive, "", 1, "<textarea>", "预览页"}}},
		{name: "colour/in text", html: `<p>Use #fff for white, and rgb(0,0,0) for black.</p>`},
		{name: "colour/svg attribute with a token", html: `<svg><path fill="var(--t1)" stroke="var(--x,#fff)" stop-color="currentColor"/></svg>`},
		{name: "colour/svg attribute outside svg", html: `<div fill="#fff"></div>`},
		{name: "colour/a declaration outside every rule", css: `color:#fff;.a{color:var(--t1)}`},

		// ---- fixed sizes past the canvas ---------------------------------
		{name: "size/width past the canvas", sizes: []uikit.Size{uikit.SizeM}, css: `.wrap{width:1200px}`,
			want: []found{{CodeOversizeWidth, "", 1, "`.wrap` 的 `width` 是 1200px，超过了 m 卡片的画布宽度 436px", "s 212×212"}}},
		{name: "size/height past the canvas", sizes: []uikit.Size{uikit.SizeS, uikit.SizeM}, css: `.list{height:300px}`,
			want: []found{{CodeOversizeHeight, "", 1, "`.list` 的 `height` 是 300px，超过了 m 卡片的画布高度 212px，放不下的部分会被裁掉", "flex: 1"}}},
		{name: "size/min-height", sizes: []uikit.Size{uikit.SizeM}, css: `body{min-height:500px}`,
			want: []found{{CodeOversizeHeight, "", 1, "`min-height` 是 500px", ""}}},
		{name: "size/no size means xl, past it", css: `.a{width:900px}`,
			want: []found{{CodeOversizeWidth, "", 1, "超过了 xl 卡片的画布宽度 660px", ""}}},
		{name: "size/no size means xl, at it", css: `.a{width:660px;height:436px}`},
		{name: "size/judged by the largest declared size, fits", sizes: []uikit.Size{uikit.SizeM, uikit.SizeL}, css: `.tp-l .a{height:300px}`},
		{name: "size/unqualified in multi-size judged by smallest height", sizes: []uikit.Size{uikit.SizeM, uikit.SizeL}, css: `.a{height:300px}`,
			want: []found{{CodeOversizeHeight, "", 1, "超过了 m 卡片的画布高度 212px", ""}}},
		{name: "size/unqualified in multi-size judged by smallest width", sizes: []uikit.Size{uikit.SizeS, uikit.SizeM}, css: `.a{width:300px}`,
			want: []found{{CodeOversizeWidth, "", 1, "超过了 s 卡片的画布宽度 212px", ""}}},
		{name: "size/qualified by media query in multi-size fits", sizes: []uikit.Size{uikit.SizeS, uikit.SizeM}, css: `@media (min-width: 300px){.a{width:300px}}`},
		{name: "size/qualified by data-size in multi-size fits", sizes: []uikit.Size{uikit.SizeS, uikit.SizeM}, css: `[data-size=m] .a{width:300px}`},
		{name: "size/tp-main is not a size qualifier", sizes: []uikit.Size{uikit.SizeM, uikit.SizeL}, css: `.tp-main{height:300px}`,
			want: []found{{CodeOversizeHeight, "", 1, "超过了 m 卡片的画布高度 212px", ""}}},
		{name: "size/judged by the largest declared size, past it", sizes: []uikit.Size{uikit.SizeL, uikit.SizeM}, css: `.a{height:440px}`,
			want: []found{{CodeOversizeHeight, "", 1, "超过了 l 卡片的画布高度 436px", ""}}},
		{name: "size/inline", html: `<div style="width:1000px">x</div>`,
			want: []found{{CodeOversizeWidth, "", 1, "`<div>` 的 `width` 是 1000px", ""}}},
		{name: "size/with !important", sizes: []uikit.Size{uikit.SizeM}, css: `.a{width:1000px !important}`,
			want: []found{{CodeOversizeWidth, "", 1, "`.a` 的 `width` 是 1000px", ""}}},
		{name: "size/logical property", sizes: []uikit.Size{uikit.SizeM}, css: `.a{inline-size:1200px}`,
			want: []found{{CodeOversizeWidth, "", 1, "`inline-size` 是 1200px", ""}}},
		{name: "size/px in upper case", sizes: []uikit.Size{uikit.SizeM}, css: `.a{width:500PX}`,
			want: []found{{CodeOversizeWidth, "", 1, "500PX", ""}}},
		{name: "size/fractional", sizes: []uikit.Size{uikit.SizeM}, css: `.a{height:212.5px}`,
			want: []found{{CodeOversizeHeight, "", 1, "212.5px", ""}}},
		{name: "size/at the canvas", sizes: []uikit.Size{uikit.SizeS}, css: `.a{width:212px;height:212px}`},
		{name: "size/percentages and viewport units", css: `html,body{height:100%;min-height:100vh}.a{width:100vw;height:calc(100% - 20px)}`},
		{name: "size/a maximum is a ceiling", css: `.a{max-width:2000px;max-height:2000px}`},
		{name: "size/other properties", css: `.a{font-size:900px;border-width:900px;margin:900px;padding:900px;top:900px}`},
		{name: "size/from a variable", css: `.a{width:var(--w)}`},
		{name: "size/in a container query, short enough", css: `@container (max-height:165px){.tp .tp-row{height:28px}}`},

		// ---- scrollbars --------------------------------------------------
		{name: "scroll/overflow auto", css: `.list{overflow:auto}`,
			want: []found{{CodeScrollbar, "", 1, "`.list` 的 `overflow` 是 auto，会出现滚动条", "不要滚动"}}},
		{name: "scroll/overflow-y scroll", css: `.list{overflow-y:scroll}`,
			want: []found{{CodeScrollbar, "", 1, "`overflow-y` 是 scroll", ""}}},
		{name: "scroll/two values", css: `.list{overflow:hidden auto}`,
			want: []found{{CodeScrollbar, "", 1, "`overflow` 是 auto", ""}}},
		{name: "scroll/with !important", css: `html{overflow:scroll !important}`,
			want: []found{{CodeScrollbar, "", 1, "`html` 的 `overflow` 是 scroll", ""}}},
		{name: "scroll/hidden", css: `html,body{overflow:hidden}.a{overflow-x:hidden;overflow-y:clip}`},
		{name: "scroll/from a variable", css: `.a{overflow:var(--o)}`},
		{name: "scroll/visible", css: `.a{overflow:visible}`},
		{name: "scroll/another property with the word", css: `.a{scroll-behavior:auto;overflow-anchor:none}`},

		// ---- what comes from another origin ------------------------------
		{name: "external/@import url", html: `<style>@import url(https://fonts.example.com/css2?family=Inter&display=swap);\n.a{color:var(--t1)}</style>`,
			want: []found{{CodeExternalResource, "", 1, "`@import` 从外部引入了样式表 https://fonts.example.com/css2", "kit 的字体栈"}}},
		{name: "external/@import string", css: `@charset "utf-8";@import "https://cdn.example.com/a.css" screen;`,
			want: []found{{CodeExternalResource, "", 1, "`@import` 从外部引入了样式表 https://cdn.example.com/a.css", ""}}},
		{name: "external/@import without a scheme", css: `@import url(//cdn.example.com/a.css);`,
			want: []found{{CodeExternalResource, "", 1, "//cdn.example.com/a.css", ""}}},
		{name: "external/link stylesheet", html: `<link href="https://cdn.example.com/a.css" rel="stylesheet">`,
			want: []found{{CodeExternalResource, "", 1, "`<link>` 从外部引入了样式表 https://cdn.example.com/a.css", "<style>"}}},
		{name: "external/link font", html: `<link rel="preload" href="https://fonts.example.com/x.woff2" as="font" crossorigin>`,
			want: []found{{CodeExternalFont, "", 1, "`<link>` 从外部加载字体 https://fonts.example.com/x.woff2", "@font-face"}}},
		{name: "external/link other", html: `<link rel="icon" href="https://example.com/favicon.ico">`,
			want: []found{{CodeExternalResource, "", 1, "`<link>` 从外部加载了资源 https://example.com/favicon.ico", ""}}},
		{name: "external/script", html: `<html><head></head><body><script src="https://cdn.example.com/a.js"></script></body></html>`,
			want: []found{{CodeExternalResource, "", 1, "`<script>` 从外部引入了脚本 https://cdn.example.com/a.js", "<script>"}}},
		{name: "external/upper-case markup", html: `<SCRIPT SRC="HTTPS://CDN.EXAMPLE.COM/A.JS"></SCRIPT>`,
			want: []found{{CodeExternalResource, "", 1, "HTTPS://CDN.EXAMPLE.COM/A.JS", ""}}},
		{name: "external/url in a rule", css: `.a{background:url(https://example.com/a.png) no-center}`,
			want: []found{{CodeExternalResource, "", 1, "`.a` 的 `background` 从外部加载了资源 https://example.com/a.png", "托管目录"}}},
		{name: "external/quoted url without a scheme", css: `.a{background-image:url("//cdn.example.com/a.png")}`,
			want: []found{{CodeExternalResource, "", 1, "//cdn.example.com/a.png", ""}}},
		{name: "external/@font-face", css: `@font-face{font-family:X;src:url(https://fonts.example.com/x.woff2) format("woff2")}`,
			want: []found{{CodeExternalFont, "", 1, "`@font-face` 的 `src` 从外部加载字体 https://fonts.example.com/x.woff2", "var(--font)"}}},
		{name: "external/@font-face with a local fallback", css: `@font-face{font-family:X;src:local("Arial"),url(//example.com/x.woff2)}`,
			want: []found{{CodeExternalFont, "", 1, "//example.com/x.woff2", ""}}},
		{name: "external/stylesheet of the package is followed", html: `<html><head><link rel="stylesheet" href="css/app.css?v=2"></head><body></body></html>`,
			files: map[string]string{"css/app.css": ".a{color:var(--t1)}\n.b{height:900px}\n"},
			want:  []found{{CodeOversizeHeight, "css/app.css", 2, "`.b` 的 `height` 是 900px", ""}}},
		{name: "external/two links to one stylesheet count once", html: `<link rel="stylesheet" href="a.css"><link rel="stylesheet" href="./a.css">`,
			files: map[string]string{"a.css": ".b{color:#fff}"},
			want:  []found{{CodeHardcodedColor, "a.css", 1, "`#fff`", ""}}},
		{name: "external/@namespace is a name, not a file", css: `@namespace url(http://www.w3.org/2000/svg);@namespace svg url(http://www.w3.org/2000/svg);`},
		{name: "external/data address", css: `.a{background:url(data:image/png;base64,AAAA)}`},
		{name: "external/reference into the page", css: `.a{mask:url(#m);clip-path:url(#c);fill:url(#grad)}`},
		{name: "external/local file", css: `.a{background:url(./a.png);cursor:url(a.cur),pointer}`},
		{name: "external/img https is allowed", html: `<img src="https://example.com/a.png" alt="">`},
		{name: "external/img http blocked", html: `<img src="http://example.com/a.png" alt="">`,
			want: []found{{CodeExternalResource, "", 1, "明文 http://", "Mixed Content"}}},
		{name: "external/img loopback ip blocked", html: `<img src="https://127.0.0.1:8080/a.png" alt="">`,
			want: []found{{CodeExternalResource, "", 1, "本机或内网", ""}}},
		{name: "external/img localhost blocked", html: `<img src="https://localhost:3000/a.png" alt="">`,
			want: []found{{CodeExternalResource, "", 1, "本机或内网", ""}}},
		{name: "external/img lan ip blocked", html: `<img src="https://192.168.1.20/poster.jpg" alt="">`,
			want: []found{{CodeExternalResource, "", 1, "本机或内网", ""}}},
		{name: "external/img 10.x ip blocked", html: `<img src="https://10.0.0.5/poster.jpg" alt="">`,
			want: []found{{CodeExternalResource, "", 1, "本机或内网", ""}}},
		{name: "external/img ipv6 loopback blocked", html: `<img src="https://[::1]/a.png" alt="">`,
			want: []found{{CodeExternalResource, "", 1, "本机或内网", ""}}},
		{name: "external/img protocol-relative lan ip blocked", html: `<img src="//192.168.1.20/a.png" alt="">`,
			want: []found{{CodeExternalResource, "", 1, "本机或内网", ""}}},
		{name: "external/img proxy path allowed", html: `<img src="/api/apps/plex/integrations/p/proxy/thumb.jpg" alt="">`},
		{name: "external/img relative and data allowed", html: `<img src="./poster.png" alt=""><img src="data:image/png;base64,AAAA" alt="">`},

		// ---- interactive elements on home-screen cards -------------------
		{name: "interactive/button blocked", html: `<button type="button">刷新</button>`,
			want: []found{{CodeCardInteractive, "", 1, "<button> 是交互控件", "预览页"}}},
		{name: "interactive/input select form blocked", html: `<form><input type="text"><select><option>a</option></select></form>`,
			want: []found{
				{CodeCardInteractive, "", 1, "<form> 是交互控件", ""},
				{CodeCardInteractive, "", 1, "<input> 是交互控件", ""},
				{CodeCardInteractive, "", 1, "<select> 是交互控件", ""},
			}},
		{name: "external/local link without files to read", html: `<link rel="stylesheet" href="app.css">`},
		{name: "external/local link that is not there", html: `<link rel="stylesheet" href="app.css">`, files: map[string]string{}},
		{name: "external/link above the package", html: `<link rel="stylesheet" href="../app.css">`, files: map[string]string{"../app.css": ".b{color:#fff}"}},
		{name: "external/link by the site root", html: `<link rel="stylesheet" href="/app.css">`, files: map[string]string{"/app.css": ".b{color:#fff}"}},
		{name: "external/stylesheet that @imports another", html: `<link rel="stylesheet" href="a.css">`,
			files: map[string]string{"a.css": `@import "b.css";.b{color:#fff}`, "b.css": `.c{color:#000}`},
			want:  []found{{CodeHardcodedColor, "a.css", 1, "`.b` 的 `color` 写死了颜色 `#fff`", ""}}},

		// ---- animations that never stop ---------------------------------
		{name: "animation/infinite", css: `.dot{animation:pulse 2s linear infinite}`,
			want: []found{{CodeIdleAnimation, "", 1, "`.dot` 的 `animation` 带 infinite，动画会一直播放", "去掉 infinite"}}},
		{name: "animation/upper case", css: `.a{animation:PULSE 1s INFINITE}`,
			want: []found{{CodeIdleAnimation, "", 1, "带 infinite", ""}}},
		{name: "animation/iteration count", css: `.a{animation-name:pulse;animation-iteration-count:infinite}`,
			want: []found{{CodeIdleAnimation, "", 1, "`animation-iteration-count` 带 infinite", ""}}},
		{name: "animation/a finite count", css: `.a{animation:pulse 2s 3}.b{animation:pulse 1s ease-out}`},
		{name: "animation/none", css: `.a{animation:none}`},
		{name: "animation/keyframes named infinite", css: `@keyframes infinite{from{opacity:0}to{opacity:1}}.a{animation-name:infinite;animation-iteration-count:2}`},

		// ---- what a whole page gets -------------------------------------
		{name: "page/everything at once", sizes: []uikit.Size{uikit.SizeM},
			html: `<!doctype html>
<html><head>
<style>
@import url('https://fonts.example.com/css2?family=Inter');
.hero { color: #ff6600; width: 900px; }
@font-face { font-family: Inter; src: url(https://fonts.example.com/inter.woff2); }
.list { overflow-y: auto; height: 300px; }
.dot { animation: pulse 1s infinite; }
</style>
<link rel="stylesheet" href="https://cdn.example.com/lib.css">
</head><body>
<div class="hero" style="background:#000">x</div>
<script src="https://cdn.example.com/a.js"></script>
</body></html>
`,
			want: []found{
				{CodeExternalResource, "index.html", 4, "`@import` 从外部引入了样式表 https://fonts.example.com/css2", ""},
				{CodeHardcodedColor, "index.html", 5, "`.hero` 的 `color` 写死了颜色 `#ff6600`", ""},
				{CodeOversizeWidth, "index.html", 5, "`.hero` 的 `width` 是 900px", ""},
				{CodeExternalFont, "index.html", 6, "`@font-face` 的 `src` 从外部加载字体", ""},
				{CodeScrollbar, "index.html", 7, "`.list` 的 `overflow-y` 是 auto", ""},
				{CodeOversizeHeight, "index.html", 7, "`.list` 的 `height` 是 300px", ""},
				{CodeIdleAnimation, "index.html", 8, "`.dot` 的 `animation` 带 infinite", ""},
				{CodeExternalResource, "index.html", 10, "`<link>` 从外部引入了样式表", ""},
				{CodeHardcodedColor, "index.html", 12, "`<div class=\"hero\">` 的 `background` 写死了颜色 `#000`", ""},
				{CodeExternalResource, "index.html", 13, "`<script>` 从外部引入了脚本", ""},
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []Finding
			opt := Options{Sizes: tc.sizes}
			if len(tc.files) > 0 {
				opt.Read = func(name string) ([]byte, bool) {
					s, ok := tc.files[name]
					return []byte(s), ok
				}
			}
			switch {
			case tc.css != "":
				got = CSS("style.css", []byte(tc.css), opt)
			default:
				got = HTML("index.html", []byte(tc.html), opt)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("findings = %d, want %d:\n%s", len(got), len(tc.want), show(got))
			}
			for i, w := range tc.want {
				f := got[i]
				file, line := w.file, w.line
				if file == "" {
					file = "index.html"
					if tc.css != "" {
						file = "style.css"
					}
				}
				if line == 0 {
					line = 1
				}
				if f.File != file {
					t.Errorf("finding %d: file = %q, want %q", i, f.File, file)
				}
				if w.line != 0 && f.Line != w.line {
					t.Errorf("finding %d: line = %d, want %d", i, f.Line, w.line)
				}
				if f.Code != w.code {
					t.Errorf("finding %d: code = %q, want %q", i, f.Code, w.code)
				}
				if !strings.Contains(f.Message, w.message) {
					t.Errorf("finding %d: message %q does not contain %q", i, f.Message, w.message)
				}
				if f.FixHint == "" || w.hint != "" && !strings.Contains(f.FixHint, w.hint) {
					t.Errorf("finding %d: fix hint = %q, want it to contain %q", i, f.FixHint, w.hint)
				}
			}
		})
	}
}

// show lists findings for a failure message.
func show(fs []Finding) string {
	var b strings.Builder
	for _, f := range fs {
		fmt.Fprintf(&b, "%s %s:%d %s → %s\n", f.Code, f.File, f.Line, f.Message, f.FixHint)
	}
	return b.String()
}

// TestEveryCodeHasAHint: a finding without a way to put it right is only half
// of one.
func TestEveryCodeHasAHint(t *testing.T) {
	seen := map[string]bool{}
	page := `<style>.a{color:#fff;width:900px;height:900px;overflow:auto;animation:x 1s infinite;` +
		`background:url(https://example.com/a.png)}@font-face{font-family:X;src:url(https://example.com/x.woff)}</style>` +
		`<script src="https://example.com/a.js"></script><button>go</button>`
	for _, f := range HTML("index.html", []byte(page), Options{}) {
		seen[f.Code] = true
		if f.FixHint == "" || f.Message == "" || f.Line != 1 || f.File != "index.html" {
			t.Errorf("incomplete finding: %+v", f)
		}
	}
	for _, c := range Codes {
		if !seen[c] {
			t.Errorf("the page gets no finding with code %s", c)
		}
	}
}

// TestKitStylesheetPasses: the kit's own stylesheet is what every page is
// measured against, so nothing in it may be a finding.
func TestKitStylesheetPasses(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "styles", "widget.css"))
	if err != nil {
		t.Fatal(err)
	}
	for _, sizes := range [][]uikit.Size{nil, {uikit.SizeS}, {uikit.SizeM, uikit.SizeL}, {uikit.SizeXL}} {
		if got := CSS("kit.css", raw, Options{Sizes: sizes}); len(got) != 0 {
			t.Fatalf("sizes %v: the kit stylesheet has findings:\n%s", sizes, show(got))
		}
	}
}

// TestFindingsAreBounded: a page that is wrong everywhere is answered with
// the first MaxFindings findings, and no more.
func TestFindingsAreBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString("<style>\n")
	for i := 0; i < MaxFindings*2; i++ {
		b.WriteString(".a{color:#fff}\n")
	}
	b.WriteString("</style>")
	if got := HTML("index.html", []byte(b.String()), Options{}); len(got) != MaxFindings {
		t.Fatalf("findings = %d, want %d", len(got), MaxFindings)
	}
}

// TestNothingToRead: a page that is not markup comes back with nothing, and
// the check does not hang or panic on it.
func TestNothingToRead(t *testing.T) {
	for _, src := range []string{"", "<", "<!", "<!doctype html>", "<div", "<div style=", "<style", "<<<>>", "</", "<3 hearts", "<style>.a{", "<style>.a{color:", "<div title=\"x"} {
		if got := HTML("index.html", []byte(src), Options{}); len(got) != 0 {
			t.Errorf("%q: findings = %s", src, show(got))
		}
	}
}

func TestPreviewAllowsScrollbarAndUsesPreviewCanvas(t *testing.T) {
	src := `<style>.scroller{overflow-y:auto}.box{width:500px;height:600px}</style>`
	// Card mode flags both scrollbar and oversize_height (xl is 660x436).
	card := HTML("index.html", []byte(src), Options{})
	if len(card) != 2 {
		t.Fatalf("card findings = %s, want 2", show(card))
	}
	// Portrait preview (420x712): scrollbar skipped, width 500 > 420 flagged, height 600 <= 712 ok.
	portrait := HTML("index.html", []byte(src), Options{Preview: true})
	if len(portrait) != 1 || portrait[0].Code != CodeOversizeWidth {
		t.Fatalf("portrait preview findings = %s, want 1 oversize_width", show(portrait))
	}
	// Landscape preview (1160x720): scrollbar skipped, width 500 <= 1160 ok, height 600 <= 720 ok.
	landscape := HTML("index.html", []byte(src), Options{Preview: true, PreviewOrientation: "landscape"})
	if len(landscape) != 0 {
		t.Fatalf("landscape preview findings = %s, want 0", show(landscape))
	}
	tall := `<style>.scroller{overflow-y:auto}.box{width:500px;height:800px}</style>`
	landscapeTall := HTML("index.html", []byte(tall), Options{Preview: true, PreviewOrientation: "landscape"})
	if len(landscapeTall) != 1 || landscapeTall[0].Code != CodeOversizeHeight {
		t.Fatalf("tall landscape preview findings = %s, want 1 oversize_height", show(landscapeTall))
	}
}

func TestPreviewAllowsInteractiveControls(t *testing.T) {
	src := `<form><input type="text"><select><option>1</option></select><textarea></textarea><button type="button">Go</button></form>`
	if got := HTML("index.html", []byte(src), Options{Preview: true}); len(got) != 0 {
		t.Fatalf("preview should allow interactive controls, got:\n%s", show(got))
	}
}
