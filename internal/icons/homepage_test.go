package icons

import (
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

func TestParseLinkAttrs(t *testing.T) {
	attrs := parseLinkAttrs(`<LINK rel = 'shortcut icon' href=/f.png Sizes="32x32">`)
	if attrs["rel"] != "shortcut icon" || attrs["href"] != "/f.png" || attrs["sizes"] != "32x32" {
		t.Fatalf("attrs = %v", attrs)
	}
	attrs = parseLinkAttrs(`<link rel="manifest" href="/m.json">`)
	if attrs["rel"] != "manifest" || attrs["href"] != "/m.json" {
		t.Fatalf("attrs = %v", attrs)
	}
}

func TestSizeArea(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"16x16", 256},
		{"512X512", 512 * 512},
		{"192x192", 192 * 192},
		{"96×96", 96 * 96},
		{"any", anySize},
		{"ANY", anySize},
		{"", 0},
		{"garbage", 0},
	}
	for _, c := range cases {
		if got := sizeArea(c.in); got != c.want {
			t.Errorf("sizeArea(%q) = %d want %d", c.in, got, c.want)
		}
	}
}

func TestLinkIcons(t *testing.T) {
	base := "http://127.0.0.1:5191"
	html := `<head>
		<link rel="shortcut icon" href="/favicon-16.png" sizes="16x16">
		<link rel="apple-touch-icon" href="/touch.png">
		<link rel="manifest" href="site.webmanifest">
		<link rel="stylesheet" href="/x.css">
		<link rel="icon" href="https://cdn.example.com/evil.png" sizes="512x512">
	</head>`
	cands, manifest := linkIcons(html, base)
	if manifest != base+"/site.webmanifest" {
		t.Fatalf("manifest = %q", manifest)
	}
	if len(cands) != 2 {
		t.Fatalf("external icon link must be skipped, got %v", cands)
	}
	for _, c := range cands {
		if c.url == "https://cdn.example.com/evil.png" {
			t.Fatalf("external candidate kept: %+v", c)
		}
	}
	// apple-touch-icon without sizes ranks as 180², above the 16px favicon
	if cands[0].url != base+"/touch.png" || cands[1].area != 256 {
		t.Fatalf("ranking: %+v", cands)
	}
	// an unsized svg link ranks as scalable
	_, _ = linkIcons(`<link rel="icon" href="/i.svg">`, base)
	html2 := `<link rel="icon" href="/i.svg"><link rel="icon" href="/32.png" sizes="32x32">`
	cands2, _ := linkIcons(html2, base)
	if cands2[0].url != base+"/i.svg" || cands2[0].area != anySize {
		t.Fatalf("svg ranking: %+v", cands2)
	}
}

func TestManifestIcons(t *testing.T) {
	base := "http://127.0.0.1:9000"
	body := `{"name":"x","icons":[
		{"src":"/a.png","sizes":"192x192","type":"image/png"},
		{"src":"/b.svg","type":"image/svg+xml"},
		{"src":"https://evil.example.com/c.png","sizes":"512x512"},
		{"sizes":"1x1"}
	]}`
	cands := manifestIcons(body, base+"/manifest.json")
	if len(cands) != 2 {
		t.Fatalf("external and srcless entries must be dropped: %+v", cands)
	}
	if cands[0].url != base+"/b.svg" || cands[0].area != anySize {
		t.Fatalf("unsized svg should rank as scalable: %+v", cands)
	}
	if cands[1].url != base+"/a.png" || cands[1].area != 192*192 {
		t.Fatalf("sized entry: %+v", cands)
	}
	if manifestIcons("not json", base) != nil {
		t.Fatal("broken manifest should parse to nothing")
	}
}

func TestAppPort(t *testing.T) {
	cases := []struct {
		app  service.App
		want int
	}{
		{service.App{Port: 5191}, 5191},
		{service.App{LocalURL: "http://127.0.0.1:8123/"}, 8123},
		{service.App{Port: 70000}, 0},
		{service.App{}, 0},
		{service.App{LocalURL: "no port here"}, 0},
	}
	for _, c := range cases {
		if got := appPort(c.app); got != c.want {
			t.Errorf("appPort(%+v) = %d want %d", c.app, got, c.want)
		}
	}
}
