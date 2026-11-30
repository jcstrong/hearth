// Package static installs and serves the files of static apps.
// It only touches the filesystem and HTTP; the database and the service layer
// live elsewhere.
package static

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
)

// Limits bound what Install accepts. The zero value means
// 50 MiB in total, 2000 files, 20 MiB per file.
type Limits struct {
	MaxBytes     int64
	MaxFiles     int64
	MaxFileBytes int64
}

func (l Limits) withDefaults() Limits {
	if l.MaxBytes == 0 {
		l.MaxBytes = 50 << 20
	}
	if l.MaxFiles == 0 {
		l.MaxFiles = 2000
	}
	if l.MaxFileBytes == 0 {
		l.MaxFileBytes = 20 << 20
	}
	return l
}

const (
	srcHint                  = "pass a directory, an .html file or a .zip"
	tooLargeHint             = "keep the app under 2000 files, 50 MiB in total and 20 MiB per file"
	symlinkHint              = "copy the real files; a static app must not contain symbolic links"
	entryHint                = "pass --entry <file> pointing at a file inside the package (default index.html)"
	defaultEntry             = "index.html"
	dirPerm      os.FileMode = 0o755
	filePerm     os.FileMode = 0o644
)

// Installed reports what Install copied; Entry is the cleaned entry path.
type Installed struct {
	Files int
	Bytes int64
	Entry string
}

// Install copies src — a directory, a single .html/.htm file or a .zip — into
// dst, which must not exist and is created here. entry is the app's entry
// file, "" meaning index.html. On error dst is removed and the error is a
// herr.Error with code static_path_invalid, static_symlink, static_too_large
// or static_entry_missing.
func Install(src, dst, entry string, lim Limits) (Installed, error) {
	lim = lim.withDefaults()
	entry, err := cleanEntry(entry)
	if err != nil {
		return Installed{}, err
	}
	fi, err := os.Stat(src)
	if err != nil {
		return Installed{}, herr.New("static_path_invalid", fmt.Sprintf("cannot read %s", src), srcHint)
	}
	var ins Installed
	switch {
	case fi.IsDir():
		ins, err = withDst(dst, func() (Installed, error) { return installDir(src, dst, lim) })
	case fi.Mode().IsRegular() && isHTMLName(src):
		ins, err = withDst(dst, func() (Installed, error) { return installFile(src, dst, lim) })
	case fi.Mode().IsRegular() && strings.EqualFold(filepath.Ext(src), ".zip"):
		ins, err = withDst(dst, func() (Installed, error) { return installZip(src, dst, lim) })
	default:
		err = herr.New("static_path_invalid", fmt.Sprintf("%s is not a directory, an .html file or a .zip", src), srcHint)
	}
	if err != nil {
		return Installed{}, err
	}
	efi, err := os.Lstat(filepath.Join(dst, filepath.FromSlash(entry)))
	if err != nil || !efi.Mode().IsRegular() {
		_ = os.RemoveAll(dst)
		return Installed{}, herr.New("static_entry_missing",
			fmt.Sprintf("entry file %s is missing from the package", entry), entryHint)
	}
	ins.Entry = entry
	return ins, nil
}

// withDst creates dst (which must not exist), runs fn and removes dst again
// when fn fails.
func withDst(dst string, fn func() (Installed, error)) (Installed, error) {
	if err := os.MkdirAll(filepath.Dir(dst), dirPerm); err != nil {
		return Installed{}, pathErr(err, "create "+filepath.Dir(dst))
	}
	if err := os.Mkdir(dst, dirPerm); err != nil {
		return Installed{}, pathErr(err, "create "+dst)
	}
	ins, err := fn()
	if err != nil {
		_ = os.RemoveAll(dst)
		return Installed{}, err
	}
	return ins, nil
}

// cleanEntry validates and normalizes the entry path: "" means index.html,
// backslashes are separators, and the result must stay inside the package.
func cleanEntry(entry string) (string, error) {
	if entry == "" {
		return defaultEntry, nil
	}
	e := strings.ReplaceAll(entry, "\\", "/")
	c := path.Clean(e)
	if path.IsAbs(e) || c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", herr.New("static_path_invalid",
			fmt.Sprintf("entry %q must be a path inside the package", entry),
			"pass --entry as a relative path, e.g. index.html")
	}
	return c, nil
}

func isHTMLName(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	return ext == ".html" || ext == ".htm"
}

func pathErr(err error, what string) error {
	return herr.Wrap(err, "static_path_invalid", "could not "+what,
		"check that the source is readable and the data directory is writable")
}

func tooLarge(msg string) error {
	return herr.New("static_too_large", msg, tooLargeHint)
}

func symlinkErr(name string) error {
	return herr.New("static_symlink", fmt.Sprintf("%s is a symbolic link", name), symlinkHint)
}

// installDir copies a directory tree, skipping hidden entries, node_modules
// and everything that is not a regular file or directory.
func installDir(src, dst string, lim Limits) (Installed, error) {
	var ins Installed
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return pathErr(err, "read "+p)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return symlinkErr(p)
		}
		if p == src {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if name == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return pathErr(err, "resolve "+p)
		}
		info, err := d.Info()
		if err != nil {
			return pathErr(err, "read "+p)
		}
		if err := checkLimits(ins.Files, ins.Bytes, filepath.ToSlash(rel), info.Size(), lim); err != nil {
			return err
		}
		n, err := copyFile(filepath.Join(dst, filepath.FromSlash(rel)), p, lim)
		if err != nil {
			return err
		}
		ins.Files++
		ins.Bytes += n
		return nil
	})
	if err != nil {
		return Installed{}, err
	}
	return ins, nil
}

// installFile stores a single .html file as the package's index.html.
func installFile(src, dst string, lim Limits) (Installed, error) {
	fi, err := os.Stat(src)
	if err != nil {
		return Installed{}, pathErr(err, "read "+src)
	}
	if err := checkLimits(0, 0, defaultEntry, fi.Size(), lim); err != nil {
		return Installed{}, err
	}
	n, err := copyFile(filepath.Join(dst, defaultEntry), src, lim)
	if err != nil {
		return Installed{}, err
	}
	return Installed{Files: 1, Bytes: n}, nil
}

// checkLimits guards one more file of size bytes; name is only for messages.
func checkLimits(files int, total int64, name string, size int64, lim Limits) error {
	if int64(files+1) > lim.MaxFiles {
		return tooLarge(fmt.Sprintf("more than %d files", lim.MaxFiles))
	}
	if size > lim.MaxFileBytes {
		return tooLarge(fmt.Sprintf("%s is larger than %d bytes", name, lim.MaxFileBytes))
	}
	if total+size > lim.MaxBytes {
		return tooLarge("total size is over the limit")
	}
	return nil
}

// copyFile copies one regular file, creating parent directories. The returned
// size is what was actually written; a file that outgrows the per-file limit
// mid-copy (a lying zip header) is refused.
func copyFile(dstPath, srcPath string, lim Limits) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dstPath), dirPerm); err != nil {
		return 0, pathErr(err, "create "+filepath.Dir(dstPath))
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return 0, pathErr(err, "read "+srcPath)
	}
	defer in.Close()
	out, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return 0, pathErr(err, "create "+dstPath)
	}
	n, err := io.Copy(out, io.LimitReader(in, lim.MaxFileBytes+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, pathErr(err, "copy "+srcPath)
	}
	if n > lim.MaxFileBytes {
		return 0, tooLarge(fmt.Sprintf("%s is larger than %d bytes", srcPath, lim.MaxFileBytes))
	}
	return n, nil
}

// installZip extracts a zip. Backslashes count as separators; absolute paths,
// drive letters and ".." are refused; hidden segments and node_modules are
// skipped; a single shared top-level directory is stripped.
func installZip(src, dst string, lim Limits) (Installed, error) {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return Installed{}, herr.New("static_path_invalid", fmt.Sprintf("%s is not a readable zip file", src), srcHint)
	}
	defer zr.Close()
	type member struct {
		f    *zip.File
		name string
	}
	files := []member{}
	for _, f := range zr.File {
		name := zipName(f.Name)
		if name == "" {
			continue
		}
		if err := checkZipName(name); err != nil {
			return Installed{}, err
		}
		if f.Mode()&fs.ModeSymlink != 0 {
			return Installed{}, symlinkErr(f.Name)
		}
		if skipSegments(name) || f.FileInfo().IsDir() {
			continue
		}
		files = append(files, member{f: f, name: name})
	}
	names := make([]string, len(files))
	for i, m := range files {
		names[i] = m.name
	}
	if top, ok := sharedTopDir(names); ok {
		for i := range files {
			files[i].name = strings.TrimPrefix(files[i].name, top+"/")
		}
	}
	var ins Installed
	for _, m := range files {
		size := int64(m.f.UncompressedSize64)
		if err := checkLimits(ins.Files, ins.Bytes, m.name, size, lim); err != nil {
			return Installed{}, err
		}
		n, err := extract(dst, m.f, m.name, lim)
		if err != nil {
			return Installed{}, err
		}
		ins.Files++
		ins.Bytes += n
	}
	return ins, nil
}

// extract writes one zip member; like copyFile it trusts nothing about the
// declared size.
func extract(dst string, f *zip.File, name string, lim Limits) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, pathErr(err, "read zip entry "+f.Name)
	}
	defer rc.Close()
	dstPath := filepath.Join(dst, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(dstPath), dirPerm); err != nil {
		return 0, pathErr(err, "create "+filepath.Dir(dstPath))
	}
	out, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return 0, pathErr(err, "create "+dstPath)
	}
	n, err := io.Copy(out, io.LimitReader(rc, lim.MaxFileBytes+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, pathErr(err, "extract "+f.Name)
	}
	if n > lim.MaxFileBytes {
		return 0, tooLarge(fmt.Sprintf("zip entry %s extracts to more than %d bytes", f.Name, lim.MaxFileBytes))
	}
	return n, nil
}

// zipName normalizes a member name: backslashes become separators, "." and
// duplicate segments collapse. "" means the entry is unusable.
func zipName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if name == "" {
		return ""
	}
	return path.Clean(name)
}

// checkZipName rejects absolute paths, drive letters and ".." segments.
func checkZipName(name string) error {
	if strings.HasPrefix(name, "/") {
		return herr.New("static_path_invalid", fmt.Sprintf("zip entry %q is an absolute path", name), srcHint)
	}
	if len(name) >= 2 && name[1] == ':' {
		return herr.New("static_path_invalid", fmt.Sprintf("zip entry %q has a drive letter", name), srcHint)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return herr.New("static_path_invalid", fmt.Sprintf("zip entry %q escapes the package", name), srcHint)
		}
	}
	return nil
}

// skipSegments reports whether any segment is hidden or node_modules.
func skipSegments(name string) bool {
	for _, seg := range strings.Split(name, "/") {
		if strings.HasPrefix(seg, ".") || seg == "node_modules" {
			return true
		}
	}
	return false
}

// sharedTopDir reports the single top-level directory shared by every member
// name.
func sharedTopDir(names []string) (string, bool) {
	if len(names) == 0 {
		return "", false
	}
	top, _, found := strings.Cut(names[0], "/")
	if !found || top == "" {
		return "", false
	}
	for _, n := range names[1:] {
		t, _, ok := strings.Cut(n, "/")
		if !ok || t != top {
			return "", false
		}
	}
	return top, true
}
