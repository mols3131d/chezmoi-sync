package syncer

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestBetterleaksCandidatePaths(t *testing.T) {
	f := setup(t)
	const (
		home   = ".config/한 글,1=2"
		source = "dot_config/한 글,1=2"
		marker = "TEST_BLOCK_12345"
	)
	file := managedFile{
		Absolute:       filepath.Join(f.dest, home),
		SourceAbsolute: filepath.Join(f.src, source),
	}
	// Neither mutable file contains the candidate. A scan that reopens
	// either file instead of checking the planned bytes must fail this test.
	put(t, file.Absolute, "newer home edit")
	put(t, file.SourceAbsolute, "newer source edit")
	for _, action := range []string{capture, deploy} {
		item := Change{Action: action, Path: home, file: file}
		for _, tc := range []struct {
			name, path string
			block      bool
		}{
			{"home", home, true},
			{"source", source, true},
			{"legacy home", file.Absolute, action == capture},
			{"unrelated", "other/한 글,1=2", false},
			{"content only", "", true},
		} {
			t.Run(action+"/"+tc.name, func(t *testing.T) {
				rule := "[[rules]]\nid='candidate'\ndescription='synthetic rule'\nregex='TEST_BLOCK_[0-9]{5}'\n"
				if tc.path != "" {
					rule += fmt.Sprintf("path=%q\n", "^"+regexp.QuoteMeta(tc.path)+"$")
				}
				put(t, filepath.Join(f.src, ".betterleaks.toml"), rule)
				err := scan(f.src, item, []byte("header\n"+marker+"\nfooter"))
				if !tc.block {
					if err != nil {
						t.Fatalf("unrelated rule rejected the candidate: %v", err)
					}
				} else if err == nil || !strings.Contains(err.Error(), "betterleaks finding") || strings.Contains(err.Error(), marker) {
					t.Fatalf("expected a redacted finding, got %v", err)
				}
			})
		}
	}
}
