package widgetlint

// The hints are the other half of a finding: what to do instead. They are
// written for whoever made the page and are shown as they are, by the
// settings page and in the warnings of widget_set.
const (
	// hintColour names the tokens of the kit by what they are for.
	hintColour = "改用 kit 的 token：文字用 var(--t1) / var(--t2) / var(--t3)，强调色用 var(--accent)，" +
		"状态用 var(--ok) / var(--warn) / var(--bad)，面与线用 var(--card-2) / var(--line-2) / var(--track)，" +
		"压在图片上的遮罩与文字用 var(--scrim) / var(--plate)"
	hintOversizeWidth  = "按逻辑画布排版（s 212×212、m 436×212、l 436×436、xl 660×436）：宽度让外层撑满（width: 100% 或 flex），不要写死超过画布的值"
	hintOversizeHeight = "高度交给 flex（flex: 1; min-height: 0），或用不超过画布高度的值；内容放不下就精简内容"
	hintScrollbar      = "卡片里不要滚动：去掉 auto / scroll（kit 已把 html、body 设为 overflow: hidden），内容放不下就精简内容"
	hintFont           = "不要外链字体：页面默认用 kit 的字体栈（不写 font-family，或写 var(--font)）；" +
		"确实要自己的字体，把字体文件放进同一个托管目录，用相对地址写 @font-face"
	hintStylesheet = "去掉它：字体用 kit 的字体栈（不写 font-family，或写 var(--font)）；" +
		"样式写进页面的 <style>，或放进同一个托管目录，用相对地址引用"
	hintFile          = "把资源放进同一个托管目录，用相对地址 url() 引用；很小的图可以直接写成 data: 地址"
	hintScript        = "把脚本写进页面的 <script>，或放进同一个托管目录，用相对地址引用"
	hintIdleAnimation = "去掉 infinite：卡片常亮在主屏上，一直播放的动画费电也分散注意；" +
		"需要动效就只在数据变化时播一次（有限次数）"
	hintImgSrc = "远程访问（Tailscale HTTPS）下明文 http:// 会触发 Mixed Content，本机/私网 IP 跨机不可达；" +
		"改用同源代理路径 /api/apps/<id>/integrations/<name>/proxy/<path>、托管目录相对路径或公共 https:// 图片地址"
	hintCardInteractive = "主屏卡片外层是 pointer-events: none，交互控件收不到点击；去掉按钮与表单控件，把交互放到预览页（widget_set --as-preview）"

	hintColourEN = "Use kit tokens instead: var(--t1) / var(--t2) / var(--t3) for text, var(--accent) for accent, " +
		"var(--ok) / var(--warn) / var(--bad) for status, var(--card-2) / var(--line-2) / var(--track) for surfaces/borders, " +
		"and var(--scrim) / var(--plate) for overlays on images"
	hintOversizeWidthEN  = "Lay out for the logical canvas (s 212×212, m 436×212, l 436×436, xl 660×436): let the outer container fill width (width: 100% or flex) instead of hardcoding a wider px value"
	hintOversizeHeightEN = "Let height flex (flex: 1; min-height: 0) or stay within the canvas height; trim content if it overflows"
	hintScrollbarEN      = "Do not scroll inside cards: remove auto / scroll (kit sets overflow: hidden on html, body) and trim content if needed"
	hintFontEN           = "Do not load external fonts: use kit's default font stack (omit font-family or use var(--font)); " +
		"if a custom font is required, place the font file in the hosted directory and reference it via relative URL in @font-face"
	hintStylesheetEN    = "Remove it: use kit's font stack and put styles in an inline <style> or a relative stylesheet in the hosted directory"
	hintFileEN          = "Place assets in the hosted directory and reference them via relative url(); small images can use data: URLs"
	hintScriptEN        = "Put scripts in an inline <script> or a relative file in the hosted directory"
	hintIdleAnimationEN = "Remove infinite: cards stay lit on the home screen, so endless animations waste battery and distract; " +
		"animate only once (finite count) when data updates"
	hintImgSrcEN = "Plain http:// triggers Mixed Content under Tailscale HTTPS, and localhost/private IPs fail remotely; " +
		"use /api/apps/<id>/integrations/<name>/proxy/<path>, a relative path in the hosted directory, or a public https:// URL"
	hintCardInteractiveEN = "Home cards wrap content in pointer-events: none, so interactive controls cannot receive clicks; remove buttons/inputs and move interactions to the preview page (widget_set --as-preview)"
)
