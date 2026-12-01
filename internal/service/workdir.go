package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/jcstrong/hearth/internal/herr"
)

// The code directory of an app (apps.workdir) is where on this machine what
// the app is made of lives. It is a pointer for people and agents — the
// settings page shows it and the agent prompt names it — and nothing in
// Hearth reads the directory. What it is by kind:
//
//   - service: the app's code directory;
//   - static: the directory the page's source was published from, not the
//     copy Hearth installed under <data dir>/static/<id>/<version>;
//   - link, adopted or added by hand: the directory the service runs from on
//     this machine — a process's working directory, a container's compose
//     project directory, never a path inside the container. A service on
//     another machine and a public site have none here, so it stays unset;
//   - builtin: none, the pages ship inside the Hearth binary; a write is
//     refused.

// maxWorkdir caps a stored code directory, like the other references an app
// carries.
const maxWorkdir = 2048

const workdirHint = "pass the directory's absolute path on this machine, e.g. /home/user/apps/demo or ~/apps/demo"

// normalizeWorkdir is a code directory as Hearth stores it: trimmed, a
// leading ~ or ~/ expanded to the home directory of the user Hearth runs
// as, and cleaned; "" clears it. The registry outlives any working
// directory, so the path has to be absolute. Control characters are refused
// because the directory is printed on one line of the agent prompt.
func normalizeWorkdir(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if len(v) > maxWorkdir {
		return "", herr.New("invalid_workdir", fmt.Sprintf("code directory is %d bytes, over the %d limit", len(v), maxWorkdir), workdirHint)
	}
	if strings.IndexFunc(v, unicode.IsControl) >= 0 {
		return "", herr.New("invalid_workdir", "code directory contains a control character", workdirHint)
	}
	if v == "~" || strings.HasPrefix(v, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", herr.New("invalid_workdir", "cannot expand ~ in the code directory: this user has no home directory", workdirHint)
		}
		v = filepath.Join(home, strings.TrimPrefix(v[1:], "/"))
	}
	if !filepath.IsAbs(v) {
		return "", herr.New("invalid_workdir", fmt.Sprintf("code directory %q is not an absolute path", v), workdirHint)
	}
	return filepath.Clean(v), nil
}

// workdirWarning is what a write says of a code directory it was given that
// is not a directory on this machine's disk, "" when it is one, when none was
// given, or when the disk does not say. A warning and not a refusal: nothing
// in Hearth reads the directory, and the disk it is on may simply not be
// mounted now.
func workdirWarning(dir string) string {
	if dir == "" {
		return ""
	}
	fi, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "代码目录 " + dir + " 在这台机器上不存在，请核对路径"
	case err == nil && !fi.IsDir():
		return "代码目录 " + dir + " 不是一个目录，请核对路径"
	}
	return ""
}

// workdirSummary is the change summary of a write that only changes the code
// directory of the app called name.
func workdirSummary(name, from, to string) string {
	switch {
	case from == "":
		return "登记 " + name + " 的代码目录"
	case to == "":
		return "清除 " + name + " 的代码目录"
	}
	return "修改 " + name + " 的代码目录"
}
