package e2e

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// A copy of this test executable can sit in front of the real chezmoi. Only
// selected tests need to observe a forbidden call or control an exact boundary.
func TestMain(m *testing.M) {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if real := os.Getenv("TEST_SYNC_REAL_CHEZMOI"); real != "" && name == "chezmoi" {
		os.Exit(intercept(real, os.Args[1:]))
	}
	code := m.Run()
	if sharedCLI.dir != "" {
		err := os.RemoveAll(sharedCLI.dir)
		// Like testing.T.TempDir, allow transient Windows file locks to clear.
		if runtime.GOOS == "windows" && err != nil {
			deadline := time.Now().Add(2 * time.Second)
			for err != nil && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
				err = os.RemoveAll(sharedCLI.dir)
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "remove test CLI:", err)
			code = 1
		}
	}
	os.Exit(code)
}

type applyProbe struct {
	Target      string
	EditPath    string
	EditContent string
	FailBefore  bool
	FailAfter   bool
}

func (s sandbox) withChezmoiProbe(t *testing.T, action applyProbe) sandbox {
	t.Helper()
	encoded, err := json.Marshal(action)
	if err != nil {
		t.Fatal(err)
	}
	real, err := exec.LookPath("chezmoi")
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	shim := filepath.Join(bin, executable("chezmoi"))
	if err := os.Link(self, shim); err != nil {
		data, err := os.ReadFile(self)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(shim, data, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s.env = append(slices.Clone(s.env),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"TEST_SYNC_REAL_CHEZMOI="+real,
		"TEST_SYNC_APPLY_PROBE="+string(encoded),
		"TEST_SYNC_LOG="+filepath.Join(s.root, "calls"),
	)
	return s
}

func (s sandbox) calls(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(s.root, "calls"))
	if err != nil {
		t.Fatalf("missing chezmoi call trace: %v", err)
	}
	return string(data)
}

func intercept(real string, args []string) int {
	var command string
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			command = arg
			break
		}
	}
	log := os.Getenv("TEST_SYNC_LOG")
	record := func(event string) {
		f, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			panic(err)
		}
		if _, err := fmt.Fprintln(f, event); err != nil {
			panic(err)
		}
		if err := f.Close(); err != nil {
			panic(err)
		}
	}
	record(command)
	if command == "state" && slices.Contains(args, "set") {
		record("state set")
	}
	var action applyProbe
	if err := json.Unmarshal([]byte(os.Getenv("TEST_SYNC_APPLY_PROBE")), &action); err != nil {
		panic(err)
	}
	matchesApply := command == "apply" && action.Target != "" && filepath.Base(args[len(args)-1]) == action.Target
	if matchesApply && action.FailBefore {
		return 23
	}
	cmd := exec.Command(real, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if e, ok := errors.AsType[*exec.ExitError](err); ok {
			return e.ExitCode()
		}
		panic(err)
	}
	if matchesApply && action.EditPath != "" {
		if err := os.WriteFile(action.EditPath, []byte(action.EditContent), 0o600); err != nil {
			panic(err)
		}
	}
	if matchesApply && action.FailAfter {
		return 23
	}
	return 0
}
