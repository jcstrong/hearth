package icons

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/service"
)

func TestStoreAndReadImage(t *testing.T) {
	r := testResolver(t)
	img := fetchedImage{data: pngBytes("cache"), kind: "png"}
	appA := service.App{ID: "demo", Name: "Demo", UpdatedAt: 7}
	e := r.storeImage(appA, "", kindURL, "http://x/y.png", img)
	if e.File != "src.png" || e.ContentType != "image/png" || e.ETag != etagOf(img.data) {
		t.Fatalf("entry = %+v", e)
	}
	// the file exists where the plan says it does
	if _, err := os.Stat(filepath.Join(r.dir, "demo", "src.png")); err != nil {
		t.Fatalf("cache file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "demo", "meta.json")); err != nil {
		t.Fatalf("meta.json missing: %v", err)
	}
	f, err := r.readImage(appA, e)
	if err != nil || string(f.Data) != string(img.data) || f.ETag != e.ETag {
		t.Fatalf("readImage: %+v %v", f, err)
	}
}

func TestCachedEntryRequiresSameSource(t *testing.T) {
	r := testResolver(t)
	appA := service.App{ID: "demo", Name: "Demo", UpdatedAt: 7}
	img := fetchedImage{data: pngBytes("v"), kind: "png"}
	r.storeImage(appA, "", kindURL, "http://x/one.png", img)
	if e := r.cachedEntry(appA, "", "http://x/other.png"); e != nil {
		t.Fatalf("different source must not hit: %+v", e)
	}
	if e := r.cachedEntry(appA, "", "http://x/one.png"); e == nil {
		t.Fatal("same source must hit")
	}
}

func TestFreshnessTTLAndUpdatedAt(t *testing.T) {
	now := time.Unix(1700000000, 0)
	r := testResolver(t)
	r.now = func() time.Time { return now }
	e := &entry{FetchedAt: now.Unix() - 100, AppUpdatedAt: 7}
	if !r.isFresh(e, 7) {
		t.Fatal("recent entry with same updated_at should be fresh")
	}
	if r.isFresh(e, 8) {
		t.Fatal("changed updated_at must invalidate")
	}
	old := &entry{FetchedAt: now.Unix() - int64(cacheTTL/time.Second) - 1, AppUpdatedAt: 7}
	if r.isFresh(old, 7) {
		t.Fatal("entry older than 24 h must be stale")
	}
}

func TestMissEntryRoundTrip(t *testing.T) {
	now := time.Unix(1700000000, 0)
	r := testResolver(t)
	r.now = func() time.Time { return now }
	appA := service.App{ID: "demo", Name: "Demo", UpdatedAt: 7}
	r.saveMiss(appA, "", probeSource(5191))
	e := r.cachedDiscovery(appA, 5191)
	if e == nil || !e.Miss {
		t.Fatalf("fresh miss should be returned: %+v", e)
	}
	// another port is another question
	if e := r.cachedDiscovery(appA, 5192); e != nil {
		t.Fatalf("miss of another port must not be reused: %+v", e)
	}
	// expiry re-opens the probe
	now = now.Add(25 * time.Hour)
	if e := r.cachedDiscovery(appA, 5191); e != nil {
		t.Fatalf("expired miss must not be reused: %+v", e)
	}
}

func TestUnsafeAppIDIsContained(t *testing.T) {
	r := testResolver(t)
	dir := r.cacheDir("../../etc")
	if !filepath.IsAbs(dir) || filepath.Base(filepath.Dir(dir)) == "etc" {
		t.Fatalf("unsafe id must not build a traversal path: %q", dir)
	}
	if filepath.Base(r.cacheDir("demo-a")) != "demo-a" {
		t.Fatalf("normal id should keep its name: %q", r.cacheDir("demo-a"))
	}
}
