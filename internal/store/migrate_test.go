package store

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// How the helper process of the many-process test is told what to do. A test
// binary run with OPENER_DIR set is that helper: it opens OPENER_DIR the
// moment OPENER_AT (unix nanoseconds) comes and prints what happened.
const (
	openerDir = "HEARTH_TEST_OPENER_DIR"
	openerAt  = "HEARTH_TEST_OPENER_AT"
)

// TestOpeningANewDatabaseFromManyProcessesAtOnce starts several processes
// that open the same new database at one agreed moment, the way a CLI
// command and a starting hearth serve can. Every one must succeed, and each
// migration must be recorded once.
func TestOpeningANewDatabaseFromManyProcessesAtOnce(t *testing.T) {
	if dir := os.Getenv(openerDir); dir != "" {
		openAt(dir, time.Unix(0, mustAtos(os.Getenv(openerAt))))
		return
	}
	want := len(allMigrationVersions())
	for round := 0; round < 4; round++ {
		dir := t.TempDir()
		const procs = 6
		// Long enough for every process to be up and waiting.
		at := time.Now().Add(800 * time.Millisecond)
		cmds := make([]*exec.Cmd, procs)
		out := make([]*strings.Builder, procs)
		for i := range cmds {
			cmd := exec.Command(os.Args[0], "-test.run=^TestOpeningANewDatabaseFromManyProcessesAtOnce$")
			cmd.Env = append(os.Environ(), openerDir+"="+dir, fmt.Sprintf("%s=%d", openerAt, at.UnixNano()))
			out[i] = &strings.Builder{}
			cmd.Stdout, cmd.Stderr = out[i], out[i]
			if err := cmd.Start(); err != nil {
				t.Fatalf("start opener %d: %v", i, err)
			}
			cmds[i] = cmd
		}
		for i, cmd := range cmds {
			if err := cmd.Wait(); err != nil {
				t.Fatalf("round %d: opener %d: %v\n%s", round, i, err, out[i])
			}
			if got := out[i].String(); !strings.Contains(got, fmt.Sprintf("applied %d", want)) {
				t.Fatalf("round %d: opener %d:\n%s", round, i, got)
			}
		}
	}
}

// openAt is what the helper process does: open the store at the given
// moment, then say how many migrations it found applied.
func openAt(dir string, at time.Time) {
	for time.Now().Before(at) {
		time.Sleep(200 * time.Microsecond)
	}
	ctx := context.Background()
	st, err := Open(ctx, dir)
	if err != nil {
		fmt.Printf("open failed: %v\n", err)
		return
	}
	defer st.Close()
	applied, err := st.AppliedMigrations(ctx)
	if err != nil {
		fmt.Printf("list failed: %v\n", err)
		return
	}
	fmt.Printf("applied %d\n", len(applied))
}

func mustAtos(s string) int64 {
	var v int64
	if _, err := fmt.Sscanf(s, "%d", &v); err != nil {
		panic(err)
	}
	return v
}

// applyMigration looks the version up again once it holds the write lock: a
// caller that found it missing just before another process applied it must
// not apply it a second time. One store, several goroutines, all of them past
// the first lookup, stands in for that moment.
func TestAMigrationFoundAppliedInsideTheLockIsSkipped(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	body, err := migrationsFS.ReadFile("migrations/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	const n = 6
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- st.applyMigration(ctx, "0001", string(body))
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("applying a recorded migration again: %v", err)
		}
	}
	applied, err := st.AppliedMigrations(ctx)
	if err != nil || len(applied) != len(allMigrationVersions()) {
		t.Fatalf("applied = %v (%v)", applied, err)
	}
}

func allMigrationVersions() []string {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		panic(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, migrationVersion(e.Name()))
	}
	return out
}
