package iconlib

import (
	"testing"
	"testing/fstest"
)

func testFS(list string, index string, svgs map[string]string) (*Lib, error) {
	meta := fstest.MapFS{"list.txt": &fstest.MapFile{Data: []byte(list)}, "index.json": &fstest.MapFile{Data: []byte(index)}}
	svg := fstest.MapFS{}
	for name, body := range svgs {
		svg["svg/"+name] = &fstest.MapFile{Data: []byte(body)}
	}
	return New(meta, svg)
}

const sampleList = `# slug,aliases…
jellyfin,jellyfinmedia
home-assistant,homeassistant,hass,hassio
adguard-home,adguard,adguardhome
`

const sampleIndex = `{"version":1,"source":"homarr-labs/dashboard-icons","license":"Apache-2.0",
 "icons":{"jellyfin":{"file":"jellyfin.svg","bytes":4,"sha256":"00112233445566778899aabbccddeeff"},
          "home-assistant":{"file":"home-assistant.svg","bytes":4,"sha256":"ffeeddccbbaa99887766554433221100"},
          "adguard-home":{"file":"adguard-home.svg","bytes":4,"sha256":"0102030405060708090a0b0c0d0e0f10"}}}`

func TestMatchByIdNameAndAlias(t *testing.T) {
	l, err := testFS(sampleList, sampleIndex, map[string]string{
		"jellyfin.svg":       "<svg/>",
		"home-assistant.svg": "<svg/>",
		"adguard-home.svg":   "<svg/>",
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		id, name, want string
	}{
		{"jellyfin", "Anything", "jellyfin"},      // by id
		{"", "Home Assistant", "home-assistant"},  // by name, spaces removed
		{"", "homeassistant", "home-assistant"},   // by alias
		{"", "HASS", "home-assistant"},            // alias is case-insensitive
		{"x-123", "AdGuard Home", "adguard-home"}, // alias from the display name
		{"unknown", "Nothing Here", ""},           // no match
		{"", "", ""},
	}
	for _, c := range cases {
		if got := l.Match(c.id, c.name); got != c.want {
			t.Errorf("Match(%q, %q) = %q, want %q", c.id, c.name, got, c.want)
		}
	}
}

func TestIconReturnsBytesAndEtag(t *testing.T) {
	l, err := testFS(sampleList, sampleIndex, map[string]string{"jellyfin.svg": "<svg>j</svg>"})
	if err != nil {
		t.Fatal(err)
	}
	data, etag, ok := l.Icon("jellyfin")
	if !ok || string(data) != "<svg>j</svg>" || etag != "0011223344556677" {
		t.Fatalf("Icon(jellyfin) = %q, %q, %v", data, etag, ok)
	}
	if _, _, ok := l.Icon("nope"); ok {
		t.Error("Icon(nope) should miss")
	}
	if l.Count() != 1 {
		t.Errorf("Count = %d, want 1", l.Count())
	}
}

func TestEmptyIndexMatchesNothing(t *testing.T) {
	l, err := testFS(sampleList, `{"version":1,"icons":{}}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Match("jellyfin", "Jellyfin"); got != "" {
		t.Errorf("empty library matched %q", got)
	}
	if l.Count() != 0 {
		t.Errorf("Count = %d, want 0", l.Count())
	}
}

func TestMissingSvgFileIsSkipped(t *testing.T) {
	// index lists two icons, only one file exists on disk
	idx := `{"version":1,"icons":{"a":{"file":"a.svg","bytes":1,"sha256":"00"},"b":{"file":"b.svg","bytes":1,"sha256":"11"}}}`
	l, err := testFS("a\nb\n", idx, map[string]string{"a.svg": "<svg/>"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := l.Icon("b"); ok {
		t.Error("b should be skipped, its file is missing")
	}
	if _, ok := l.aliases["b"]; ok {
		t.Error("b should not be matchable")
	}
}

func TestFirstLineWinsAliasConflict(t *testing.T) {
	idx := `{"version":1,"icons":{"first":{"file":"first.svg","bytes":1,"sha256":"00"},"second":{"file":"second.svg","bytes":1,"sha256":"11"}}}`
	l, err := testFS("first,shared\nsecond,shared\n", idx,
		map[string]string{"first.svg": "<svg/>", "second.svg": "<svg/>"})
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Match("", "Shared"); got != "first" {
		t.Errorf("conflicting alias resolved to %q, want first", got)
	}
}

func TestEmbeddedLibraryLoads(t *testing.T) {
	// After scripts/iconlib-update.sh has run this is the real library; the
	// placeholder state (empty index) must load as an empty library.
	if Default() == nil {
		t.Fatal("Default() is nil")
	}
	if Count() < 0 {
		t.Fatalf("Count = %d", Count())
	}
	if Count() == 0 {
		t.Log("embedded icon library is empty (script not run yet)")
	}
}
