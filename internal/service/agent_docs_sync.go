package service

import (
	"os"
	"path/filepath"

	"github.com/jcstrong/hearth/site"
)

// LocalAgentDocPath returns where Hearth stores the synced local copy of
// site/docs/agent.md inside its writable data directory.
func LocalAgentDocPath(dataDir string) string {
	return filepath.Join(dataDir, "docs", "agent.md")
}

// SyncLocalDocs writes the embedded site/docs/agent.md to
// <dataDir>/docs/agent.md atomically when missing or changed.
func SyncLocalDocs(dataDir string) (string, error) {
	dst := LocalAgentDocPath(dataDir)
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	want := site.AgentDocMD
	if cur, err := os.ReadFile(dst); err == nil && string(cur) == want {
		return dst, nil
	}
	f, err := os.CreateTemp(dir, ".agent-doc-*")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.WriteString(want); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return "", err
	}
	return dst, nil
}
