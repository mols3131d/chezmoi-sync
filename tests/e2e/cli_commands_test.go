package e2e

import (
	"testing"
)

// Exercise a trailing --json, including after a nested command's selector.
func (s sandbox) trailingJSON(t *testing.T, args ...string) report {
	t.Helper()
	return s.jsonReport(t, append(args, "--json")...)
}

func TestCLICommands(t *testing.T) {
	bin := buildCLI(t)
	for _, flag := range []string{"-test.conf", "-vtest.conf"} {
		t.Run("reject "+flag, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t, bin)
			save(t, s.src, flag, "literal\n")
			save(t, s.src, "other", "unrelated\n")
			got := s.cli(t, "sync", flag, "--apply", "--json")
			if got.code != 2 || got.stdout != "" || got.stderr == "" {
				t.Errorf("unexpected streams: %+v", got)
			}
			wantMissing(t, s.home, "other")
			wantMissing(t, s.home, flag)
			wantMissing(t, s.home, ".chezmoi-sync")
		})
	}
	t.Run("literal test flag", func(t *testing.T) {
		t.Parallel()
		s := newSandbox(t, bin)
		save(t, s.src, "-test.conf", "literal\n")
		save(t, s.src, "other", "unrelated\n")
		preview := s.json(t, "sync", "--", "-test.conf")
		preview.expect(t, true, "")
		preview.plan(t, "apply -test.conf")
		wantMissing(t, s.home, "-test.conf")
		s.json(t, "sync", "--apply", "--", "-test.conf").expect(t, true, "", "-test.conf")
		checkFile(t, s.home, "-test.conf", "literal\n")
		wantMissing(t, s.home, "other")
	})
}
