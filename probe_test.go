package main

import (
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

func (s sandbox) probe(t *testing.T, mode string) sandbox {
	t.Helper()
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
	s.env = append(s.env,
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"TEST_SYNC_REAL_CHEZMOI="+real,
		"TEST_SYNC_MODE="+mode,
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
	mode := os.Getenv("TEST_SYNC_MODE")
	// Only the real baseline writer is a recovery boundary. A temporary
	// database is also used to detect conflicts during installation.
	private := slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "--persistent-state=") })
	set := command == "state" && slices.Contains(args, "set") && !private
	if set {
		record("state set")
	}
	if set && mode == "fail-state" {
		return 23
	}
	// Distinguish the last mapping lookup from the identical preflight
	// lookup, including when several files share a parent.
	liveMapping := false
	if (mode == "create-parent" || strings.HasPrefix(mode, "change-parent-")) &&
		command == "source-path" && slices.Contains(args, "--") {
		checked, err := os.ReadFile(log + ".preview")
		liveMapping = err == nil && string(checked) == args[len(args)-1]
	}
	if strings.HasPrefix(mode, "change-parent-") && liveMapping && filepath.Base(args[len(args)-1]) == "b" {
		parent := filepath.Dir(args[len(args)-1])
		if mode != "change-parent-chmod" {
			if err := os.Rename(parent, parent+".saved"); err != nil {
				panic(err)
			}
			if err := os.Mkdir(parent, 0o700); err != nil {
				panic(err)
			}
		}
		if mode != "change-parent-same" {
			if err := os.Chmod(parent, 0o755); err != nil {
				panic(err)
			}
		}
		record("parent changed")
	}
	if set && mode == "pause-state" {
		if err := os.WriteFile(log+".ready", nil, 0o600); err != nil || !waitForFile(log+".release") {
			return 24
		}
	}
	// Observe both sides of each child call. In particular this catches
	// writing a marker and restoring the prior file after a failed verify.
	if path := os.Getenv("TEST_SYNC_WATCH_TARGET"); path != "" {
		observe := func() {
			if data, err := os.ReadFile(path); err == nil && strings.Contains(string(data), marker) {
				record("unscanned content")
			}
		}
		observe()
		defer observe()
	}
	writing := mode == "observe" && command == "apply" && !slices.Contains(args, "--dry-run") && slices.Contains(args, "--include=files")
	if writing {
		target := args[len(args)-1]
		parent := filepath.Dir(target)
		if filepath.Base(parent) == ".existing" {
			if info, err := os.Stat(parent); err != nil || info.Mode().Perm() != 0o700 {
				record("unprotected parent")
			}
		}
		defer func() {
			if data, err := os.ReadFile(target); err == nil && strings.Contains(string(data), marker) {
				record("unscanned content")
			}
		}()
	}
	if mode == "fail-second" && command == "verify" {
		data, err := os.ReadFile(log)
		if err != nil {
			panic(err)
		}
		if strings.Count(string(data), "verify\n") == 2 {
			if err := os.WriteFile(log+".failed", []byte(filepath.Base(args[len(args)-1])), 0o600); err != nil {
				panic(err)
			}
			return 17
		}
	}
	if mode == "edit" && command == "re-add" {
		// Simulate an editor's atomic save during the preflight re-add.
		if err := os.Rename(log+".edit", os.Getenv("TEST_SYNC_EDIT_TARGET")); err != nil {
			panic(err)
		}
	}
	cmd := exec.Command(real, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			return e.ExitCode()
		}
		panic(err)
	}
	if mode == "corrupt-capture" && command == "re-add" && private && !slices.Contains(args, "--dry-run") {
		// Only alter the real command's output. re-add may change its name.
		for _, arg := range args {
			src, ok := strings.CutPrefix(arg, "--source=")
			if !ok {
				continue
			}
			files, err := os.ReadDir(src)
			if err != nil || len(files) != 1 || !files[0].Type().IsRegular() {
				panic("expected one private source file")
			}
			path := filepath.Join(src, files[0].Name())
			if data, err := os.ReadFile(path); err != nil || string(data) != "edited\n" {
				panic("private re-add did not capture the home edit")
			}
			if err := os.WriteFile(path, []byte(marker), 0o600); err != nil {
				panic(err)
			}
			record("corrupted private capture")
			break
		}
	}
	if mode == "remap" && (command == "re-add" || command == "apply") && slices.Contains(args, "--dry-run") {
		if err := os.WriteFile(filepath.Join(os.Getenv("TEST_SYNC_SOURCE"), ".chezmoiroot"), []byte("second\n"), 0o600); err != nil {
			panic(err)
		}
		record("remapped")
	}
	if mode == "change-root-mode" && (command == "re-add" || command == "apply") && slices.Contains(args, "--dry-run") {
		if err := os.Chmod(os.Getenv("TEST_SYNC_ROOT"), 0o755); err != nil {
			panic(err)
		}
		record("root changed")
	}
	if (mode == "create-parent" || strings.HasPrefix(mode, "change-parent-")) && command == "apply" && slices.Contains(args, "--dry-run") {
		if err := os.WriteFile(log+".preview", []byte(args[len(args)-1]), 0o600); err != nil {
			panic(err)
		}
	}
	if (mode == "create-parent" && liveMapping) ||
		(mode == "early-parent" && command == "apply" && slices.Contains(args, "--dry-run")) {
		parent := filepath.Dir(args[len(args)-1])
		if err := os.Mkdir(parent, 0o700); err == nil {
			if err := os.WriteFile(filepath.Join(parent, "other"), []byte("private\n"), 0o600); err != nil {
				panic(err)
			}
			record("created private parent")
		} else if !os.IsExist(err) {
			panic(err)
		}
	}
	if set && mode == "lost-reply" {
		return 23
	}
	if set && mode == "chmod-source" {
		if err := os.Chmod(os.Getenv("TEST_SYNC_SOURCE"), 0o644); err != nil {
			panic(err)
		}
		record("source mode changed")
	}
	if (mode == "reset-state" || mode == "reset-batch") && command == "verify" {
		events, err := os.ReadFile(log)
		if err != nil {
			panic(err)
		}
		at := 2
		if mode == "reset-batch" {
			at = 3
		}
		if strings.Count(string(events), "verify\n") == at {
			key := filepath.ToSlash(args[len(args)-1])
			if err := exec.Command(real, "state", "set", "--bucket=entryState", "--key="+key, "--value="+os.Getenv("TEST_SYNC_OLD_STATE")).Run(); err != nil {
				panic(err)
			}
			record("baseline reset")
			if dir := os.Getenv("TEST_SYNC_READONLY_JOURNAL"); dir != "" {
				if err := os.Chmod(dir, 0o500); err != nil {
					panic(err)
				}
			}
		}
	}
	if set && mode == "pause-state" {
		if err := os.WriteFile(log+".complete", nil, 0o600); err != nil {
			return 25
		}
	}
	if mode == "move-root" && command == "dump" {
		// Move the checkout only after a dry-run capture has completed.
		// The next live operation must not target the replacement.
		if _, err := os.Stat(log + ".armed"); err == nil {
			if err := os.Remove(log + ".armed"); err != nil {
				panic(err)
			}
			source := os.Getenv("TEST_SYNC_SOURCE")
			if err := os.Rename(source, log+".saved"); err != nil {
				panic(err)
			}
			if err := os.Symlink(log+".other", source); err != nil {
				panic(err)
			}
		}
	}
	if mode == "move-root" && command == "re-add" {
		if err := os.WriteFile(log+".armed", nil, 0o600); err != nil {
			panic(err)
		}
	}
	return 0
}

func waitForFile(path string) bool {
	end := time.Now().Add(60 * time.Second)
	for time.Now().Before(end) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}
