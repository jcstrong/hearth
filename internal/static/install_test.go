package static

import (
	"archive/zip"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/herr"
)

func errCode(err error) string {
	var he *herr.Error
	if errors.As(err, &he) {
		return he.Code
	}
	return "<not herr>"
}

// zipEntry is one member of a test zip; mode adds e.g. fs.ModeSymlink.
type zipEntry struct {
	name    string
	content string
	mode    fs.FileMode
}

func writeZip(t *testing.T, entries []zipEntry) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "site.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Store}
		h.SetMode(e.mode | 0o644)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), dirPerm); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), filePerm); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// fileList returns every file under root as name → content.
func fileList(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func dstUnder(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "site")
}

// TestInstall walks the P7 fixture table of M4 批次计划 §3.5.
func TestInstall(t *testing.T) {
	d3 := func(t *testing.T) string {
		return writeDir(t, map[string]string{
			"index.html":        "i",
			".env":              "e",
			"node_modules/a.js": "a",
			"sub/b.html":        "b",
		})
	}
	cases := []struct {
		name      string
		src       func(t *testing.T) string
		entry     string
		lim       Limits
		wantErr   string
		want      map[string]string
		files     int
		wantEntry string
	}{
		{
			name: "Z1 zip strips the single top-level directory",
			src: func(t *testing.T) string {
				return writeZip(t, []zipEntry{
					{"site/index.html", "i", 0},
					{"site/app.js", "j", 0},
					{"site/hearth/widget/today.html", "w", 0},
				})
			},
			want:      map[string]string{"index.html": "i", "app.js": "j", "hearth/widget/today.html": "w"},
			files:     3,
			wantEntry: "index.html",
		},
		{
			name: "Z2 zip without a top directory stays as is",
			src: func(t *testing.T) string {
				return writeZip(t, []zipEntry{{"index.html", "i", 0}, {"img/a.png", "p", 0}})
			},
			want:      map[string]string{"index.html": "i", "img/a.png": "p"},
			files:     2,
			wantEntry: "index.html",
		},
		{
			name: "Z3 zip entry with ..",
			src: func(t *testing.T) string {
				return writeZip(t, []zipEntry{{"../evil.html", "x", 0}})
			},
			wantErr: "static_path_invalid",
		},
		{
			name: "Z4 zip entry with an absolute path",
			src: func(t *testing.T) string {
				return writeZip(t, []zipEntry{{"/etc/x", "x", 0}})
			},
			wantErr: "static_path_invalid",
		},
		{
			name: "Z5 zip entry that is a symlink",
			src: func(t *testing.T) string {
				return writeZip(t, []zipEntry{{"link", "/etc/passwd", fs.ModeSymlink}, {"index.html", "i", 0}})
			},
			wantErr: "static_symlink",
		},
		{
			name: "Z6 zip skips hidden and node_modules entries",
			src: func(t *testing.T) string {
				return writeZip(t, []zipEntry{
					{"site/.git/config", "c", 0},
					{"site/.DS_Store", "d", 0},
					{"site/node_modules/x.js", "x", 0},
					{"site/index.html", "i", 0},
				})
			},
			want:      map[string]string{"index.html": "i"},
			files:     1,
			wantEntry: "index.html",
		},
		{
			name: "Z7 zip without the default entry",
			src: func(t *testing.T) string {
				return writeZip(t, []zipEntry{{"site/about.html", "a", 0}})
			},
			wantErr: "static_entry_missing",
		},
		{
			name: "Z8 zip over the file-count limit",
			src: func(t *testing.T) string {
				return writeZip(t, []zipEntry{
					{"a.html", "1", 0}, {"b.html", "2", 0}, {"c.html", "3", 0}, {"d.html", "4", 0},
				})
			},
			lim:     Limits{MaxFiles: 3},
			wantErr: "static_too_large",
		},
		{
			name: "Z9 zip over the per-file limit",
			src: func(t *testing.T) string {
				return writeZip(t, []zipEntry{{"index.html", strings.Repeat("x", 2048), 0}})
			},
			lim:     Limits{MaxFileBytes: 1024},
			wantErr: "static_too_large",
		},
		{
			name: "D1 directory containing a symlink",
			src: func(t *testing.T) string {
				dir := writeDir(t, map[string]string{"index.html": "i"})
				if err := os.Symlink("/etc/passwd", filepath.Join(dir, "p")); err != nil {
					t.Fatal(err)
				}
				return dir
			},
			wantErr: "static_symlink",
		},
		{
			name: "D2 single html file becomes index.html",
			src: func(t *testing.T) string {
				dir := writeDir(t, map[string]string{"report.html": "r"})
				return filepath.Join(dir, "report.html")
			},
			want:      map[string]string{defaultEntry: "r"},
			files:     1,
			wantEntry: "index.html",
		},
		{
			name:  "D3 directory skips hidden files and node_modules",
			src:   d3,
			want:  map[string]string{"index.html": "i", "sub/b.html": "b"},
			files: 2, wantEntry: "index.html",
		},
		{
			name:  "E1 explicit entry inside the package",
			src:   d3,
			entry: "sub/b.html",
			want:  map[string]string{"index.html": "i", "sub/b.html": "b"},
			files: 2, wantEntry: "sub/b.html",
		},
		{
			name:    "E2 entry escaping the package",
			src:     d3,
			entry:   "../x.html",
			wantErr: "static_path_invalid",
		},
		{
			name: "E3 source that is neither directory nor html nor zip",
			src: func(t *testing.T) string {
				dir := writeDir(t, map[string]string{"notes.txt": "n"})
				return filepath.Join(dir, "notes.txt")
			},
			wantErr: "static_path_invalid",
		},
		{
			name: "zip with backslash separators is normalized",
			src: func(t *testing.T) string {
				return writeZip(t, []zipEntry{{`site\index.html`, "i", 0}})
			},
			want:      map[string]string{"index.html": "i"},
			files:     1,
			wantEntry: "index.html",
		},
		{
			name: "zip entry with a drive letter",
			src: func(t *testing.T) string {
				return writeZip(t, []zipEntry{{"C:/x", "x", 0}})
			},
			wantErr: "static_path_invalid",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dst := dstUnder(t)
			ins, err := Install(tc.src(t), dst, tc.entry, tc.lim)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("want error %s, got %+v", tc.wantErr, ins)
				}
				if errCode(err) != tc.wantErr {
					t.Fatalf("want error %s, got %v", tc.wantErr, err)
				}
				if _, err := os.Lstat(dst); !os.IsNotExist(err) {
					t.Fatalf("dst must not survive a failed install")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := fileList(t, dst); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("files = %v, want %v", got, tc.want)
			}
			if ins.Files != tc.files {
				t.Fatalf("Files = %d, want %d", ins.Files, tc.files)
			}
			if ins.Entry != tc.wantEntry {
				t.Fatalf("Entry = %q, want %q", ins.Entry, tc.wantEntry)
			}
			if ins.Bytes <= 0 {
				t.Fatalf("Bytes = %d, want a positive total", ins.Bytes)
			}
		})
	}
}

func TestInstallCleansOnError(t *testing.T) {
	src := writeZip(t, []zipEntry{{"../evil.html", "x", 0}})
	dst := dstUnder(t)
	if _, err := Install(src, dst, "", Limits{}); errCode(err) != "static_path_invalid" {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatal("dst must be removed after a failed install")
	}
}

func TestInstallLimitsDefaults(t *testing.T) {
	lim := Limits{}.withDefaults()
	if lim.MaxBytes != 50<<20 || lim.MaxFiles != 2000 || lim.MaxFileBytes != 20<<20 {
		t.Fatalf("defaults = %+v", lim)
	}
	// the total limit also applies to directories
	dir := writeDir(t, map[string]string{"index.html": strings.Repeat("x", 100)})
	if _, err := Install(dir, dstUnder(t), "", Limits{MaxBytes: 50}); errCode(err) != "static_too_large" {
		t.Fatalf("err = %v", err)
	}
	// a directory over the file-count limit
	big := t.TempDir()
	for i := 0; i < 4; i++ {
		if err := os.WriteFile(filepath.Join(big, string(rune('a'+i))+".html"), []byte("x"), filePerm); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Install(big, dstUnder(t), "", Limits{MaxFiles: 3}); errCode(err) != "static_too_large" {
		t.Fatalf("err = %v", err)
	}
}
