package icons

import (
	"context"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

// TestLibRef covers the lib:<slug> icon references added in M4 S4: explicit
// icon_def.src, unknown slugs, and the pseudo app the candidate pipeline
// builds (app.Icon without an icon_def).
func TestLibRef(t *testing.T) {
	lib := fakeLib{
		aliases: map[string]string{"immich": "immich"},
		icons:   map[string]string{"immich": "<svg>immich</svg>"},
	}
	_, etag, _ := lib.Icon("immich")

	// icon_def.src = lib:immich
	r := newResolver(t.TempDir())
	r.lib = lib
	r.withDefs(map[string]string{"a": `{"src":"lib:immich"}`})
	meta, err := r.Meta(context.Background(), app("a", "App A"))
	if err != nil {
		t.Fatal(err)
	}
	if meta.Type != "image" || meta.Src != "/api/apps/a/icon?v="+etag {
		t.Fatalf("meta = %+v", meta)
	}
	if !strings.HasPrefix(meta.Src, "/api/apps/a/icon?v=") {
		t.Fatalf("src = %q", meta.Src)
	}
	f, err := r.File(context.Background(), app("a", "App A"), "")
	if err != nil {
		t.Fatal(err)
	}
	if f.ContentType != "image/svg+xml" || string(f.Data) != "<svg>immich</svg>" || f.ETag != etag {
		t.Fatalf("file = %+v", f)
	}

	// unknown slug keeps the first letter and has no image bytes
	r2 := newResolver(t.TempDir())
	r2.lib = lib
	r2.withDefs(map[string]string{"b": `{"src":"lib:nope"}`})
	meta2, err := r2.Meta(context.Background(), app("b", "Nope App"))
	if err != nil {
		t.Fatal(err)
	}
	if meta2.Type != "glyph" || meta2.Src != "" || meta2.Glyph.Char != "N" {
		t.Fatalf("meta = %+v", meta2)
	}
	if _, err := r2.File(context.Background(), app("b", "Nope App"), ""); errCode(t, err) != "icon_not_found" {
		t.Fatalf("err = %v", err)
	}

	// the candidate pseudo app: app.Icon = lib:immich without an icon_def
	r3 := newResolver(t.TempDir())
	r3.lib = lib
	pseudo := service.App{ID: "cand-docker-immich-server-2283", Name: "Immich", Icon: "lib:immich"}
	meta3, err := r3.Meta(context.Background(), pseudo)
	if err != nil {
		t.Fatal(err)
	}
	if meta3.Type != "image" || meta3.Src != "/api/apps/cand-docker-immich-server-2283/icon?v="+etag {
		t.Fatalf("meta = %+v", meta3)
	}
	f3, err := r3.File(context.Background(), pseudo, "")
	if err != nil || f3.ContentType != "image/svg+xml" {
		t.Fatalf("file = %+v err = %v", f3, err)
	}
}
