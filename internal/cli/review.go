package cli

import (
	"fmt"
	"io"
	"runtime"
	"strings"
	"unicode"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
)

func printChanges(out io.Writer, r syncer.Report, opts reportOptions) {
	details := opts.verbose || opts.command == "sync" || (opts.command == "status" && opts.targets == 1)
	var review, template bool
	var preview string
	for _, item := range r.Changes {
		fmt.Fprintf(out, "%s %s  %s", item.Status, opts.path(item.Path), item.Action)
		if item.Action != "review" {
			if opts.verbose {
				fmt.Fprintf(out, "  (%s)", item.Reason)
			}
			fmt.Fprintln(out)
			if preview == "" && (item.Action == "apply" || item.Action == "re-add") {
				preview = commandTarget(item.HomeTarget(), runtime.GOOS == "windows")
			}
			continue
		}
		review = true
		reason := item.Reason
		switch item.Review.Kind {
		case syncer.TemplateEdit:
			reason = "template edited at home"
		case syncer.TemplatePermissions:
			reason = "home edit with permission changes"
		case syncer.UnconfirmedTemplate:
			reason = "template mapping or rendering unconfirmed"
		case syncer.BothChanged:
			if !details {
				reason = "both changed"
			}
		}
		fmt.Fprintf(out, "  (%s)\n", reason)
		if details && item.Review.Kind == syncer.TemplateEdit {
			template = true
			printTemplate(out, item.Review.Source, item.HomeTarget())
		}
	}
	if review && details && !template {
		fmt.Fprintln(out, "\nCompare the home and source files, resolve review items, then run 'chezmoi-sync status' again.")
	}
	if review && !details {
		if opts.targets > 0 {
			fmt.Fprintln(out, "\nAdd -v before the selected paths for review steps.")
		} else {
			fmt.Fprintln(out, "\nRun 'chezmoi-sync status -v' for review steps.")
		}
	}
	blocked := len(r.Recovery) > 0 || r.Interrupted != "" || (r.Git != nil && (r.Git.Conflicted || r.Git.Behind > 0))
	if template && preview != "" && !blocked {
		fmt.Fprintf(out, "\nPreview separately: chezmoi-sync sync --dry-run -- %s\n", preview)
	}
}

func printTemplate(out io.Writer, source, home string) {
	fmt.Fprintln(out, "   Home file and template preserved.")
	target := commandTarget(home, runtime.GOOS == "windows")
	if target == "" || source == "" || strings.IndexFunc(source, unicode.IsControl) >= 0 {
		fmt.Fprintln(out, "   Inspect the paths manually before editing.")
		return
	}
	fmt.Fprintln(out, "   Source ", source)
	fmt.Fprintln(out, "   Diff   ", "chezmoi diff --reverse --", target)
	fmt.Fprintln(out, "   Edit   ", "chezmoi edit --apply=false --watch=false --", target)
}

func commandTarget(path string, powershell bool) string {
	if path == "" || path == "." || strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return ""
	}
	if powershell {
		// PowerShell treats smart single quotes as delimiters too.
		path = strings.NewReplacer("'", "''", "‘", "‘‘", "’", "’’", "‚", "‚‚", "‛", "‛‛").Replace(path)
	} else {
		path = strings.ReplaceAll(path, "'", "'\\''")
	}
	return "'" + path + "'"
}
