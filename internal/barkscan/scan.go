// Package barkscan finds places on disk that send Bark notifications directly,
// bypassing Hearth. It is read-only, only walks directories the caller names,
// never follows symlinks, and redacts every secret it reports: a key is shown
// as its first four characters at most.
package barkscan

import (
	"bufio"
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Ref is one suspected direct Bark call site.
type Ref struct {
	File    string
	Line    int
	Kind    string // api-url | key-var | push-api
	Snippet string // redacted, at most 160 characters
	KeyHint string // first 4 characters of a literal key, else ""
}

// Stats says how much was looked at, so "nothing found" can be trusted.
type Stats struct {
	FilesScanned int
	FilesSkipped int
}

const (
	maxFileBytes = 1 << 20
	maxSnippet   = 160
)

var (
	reAPIURL    = regexp.MustCompile(`api\.day\.app/([A-Za-z0-9_-]{6,})`)
	reKeyVar    = regexp.MustCompile(`(?i)\b(bark[_-]?(?:device[_-]?)?(?:key|token))\b(\s*[=:]\s*["']?)([^\s"',;)]{6,})`)
	rePushAPI   = regexp.MustCompile(`(?i)["']?device_key["']?\s*[:=]`)
	skippedDirs = map[string]bool{
		".git": true, "node_modules": true, ".cache": true, "__pycache__": true,
		".venv": true, "venv": true, "target": true, "dist": true,
	}
)

// Scan walks each root (a directory or a single file) and returns every
// suspected direct Bark call site.
func Scan(roots []string) ([]Ref, Stats, error) {
	var refs []Ref
	var st Stats
	for _, root := range roots {
		info, err := os.Lstat(root)
		if err != nil {
			return nil, st, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			st.FilesSkipped++
			continue
		}
		if !info.IsDir() {
			scanFile(root, info.Size(), &refs, &st)
			continue
		}
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				st.FilesSkipped++
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				st.FilesSkipped++
				return nil
			}
			if d.IsDir() {
				if path != root && skippedDirs[d.Name()] {
					return fs.SkipDir
				}
				return nil
			}
			fi, err := d.Info()
			if err != nil || !fi.Mode().IsRegular() {
				st.FilesSkipped++
				return nil
			}
			scanFile(path, fi.Size(), &refs, &st)
			return nil
		})
		if err != nil {
			return nil, st, err
		}
	}
	return refs, st, nil
}

func scanFile(path string, size int64, refs *[]Ref, st *Stats) {
	if size > maxFileBytes {
		st.FilesSkipped++
		return
	}
	f, err := os.Open(path)
	if err != nil {
		st.FilesSkipped++
		return
	}
	defer f.Close()
	head := make([]byte, 8192)
	n, _ := io.ReadFull(f, head)
	if bytes.IndexByte(head[:n], 0) >= 0 {
		st.FilesSkipped++ // binary
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		st.FilesSkipped++
		return
	}
	st.FilesScanned++
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), maxFileBytes)
	line := 0
	for sc.Scan() {
		line++
		text := sc.Text()
		if r, ok := match(text); ok {
			r.File, r.Line = path, line
			*refs = append(*refs, r)
		}
	}
}

// match classifies one line. At most one Ref per line, strongest signal first.
func match(text string) (Ref, bool) {
	if m := reAPIURL.FindStringSubmatchIndex(text); m != nil {
		key := text[m[2]:m[3]]
		red := text[:m[2]] + hint(key) + "***" + text[m[3]:]
		return Ref{Kind: "api-url", Snippet: clip(red), KeyHint: hint(key)}, true
	}
	if m := reKeyVar.FindStringSubmatchIndex(text); m != nil {
		val := text[m[6]:m[7]]
		if strings.HasPrefix(val, "$") || strings.HasPrefix(val, "{") {
			// a reference to a variable, not a literal key: still a send point
			return Ref{Kind: "key-var", Snippet: clip(text)}, true
		}
		red := text[:m[6]] + "***" + text[m[7]:]
		return Ref{Kind: "key-var", Snippet: clip(redactTail(red)), KeyHint: hint(val)}, true
	}
	if rePushAPI.MatchString(text) {
		return Ref{Kind: "push-api", Snippet: clip(redactTail(text))}, true
	}
	return Ref{}, false
}

// redactTail masks any api.day.app/<key> still left on the line.
func redactTail(s string) string {
	return reAPIURL.ReplaceAllStringFunc(s, func(m string) string {
		sub := reAPIURL.FindStringSubmatch(m)
		return "api.day.app/" + hint(sub[1]) + "***"
	})
}

func hint(key string) string {
	if len(key) <= 4 {
		return key
	}
	return key[:4]
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > maxSnippet {
		return s[:maxSnippet] + "…"
	}
	return s
}
