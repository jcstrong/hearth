// Package web embeds the built front end. Vite writes its output to
// dist/app/; dist/README.md keeps the embed pattern valid before the first build.
package web

import "embed"

// Dist holds everything under dist/. The app lives in dist/app/.
//
//go:embed all:dist
var Dist embed.FS

//go:embed src/styles/widget.css
var WidgetCSS string
