package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

// seedTaskCLIApp inserts one app into a fresh data dir and returns its path.
func seedTaskCLIApp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.InsertApp(context.Background(), store.App{
		ID: "weather", HostID: "local", Name: "天气", Kind: "link", Source: "link",
		Owner: "user", Status: "active", URL: "http://192.168.1.10:8080/", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTaskOpenText(t *testing.T) {
	dir := seedTaskCLIApp(t)
	// Nothing listens where the command's listen setting points, so the
	// briefing correctly opens with the serve-down sentence.
	out, err := run(t, "task", "open", "weather", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"hearth serve 没有在", "app_id: weather", "## 2. 数据通道", "## 3. 执行步骤", "## 5. 完成标准"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

func TestTaskOpenJSON(t *testing.T) {
	dir := seedTaskCLIApp(t)
	out, err := run(t, "task", "open", "weather", "--size", "l", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var res service.TaskOpenResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("output = %q (err %v)", out, err)
	}
	if res.App != "weather" || res.Size != "l" || res.Text == "" {
		t.Fatalf("result = %+v", res)
	}
}

func TestTaskOpenRefusesMissingDataDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")
	_, err := run(t, "task", "open", "weather", "--data-dir", dir)
	if err == nil {
		t.Fatal("expected an error for a data dir without a database")
	}
	if _, serr := os.Stat(dir); serr == nil {
		t.Fatal("the data dir was created by a read-only command")
	}
}

func TestTaskOpenUnknownApp(t *testing.T) {
	dir := seedTaskCLIApp(t)
	_, err := run(t, "task", "open", "nope", "--data-dir", dir)
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v, want not_found naming the app", err)
	}
}
