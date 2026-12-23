// chezmoi-sync plans and reconciles managed files using chezmoi's own state.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const usage = `chezmoi-sync status [--json] [path ...]
chezmoi-sync update [--json]
chezmoi-sync sync [--dry-run | --apply] [--json] [path ...]

status  Compare home, rendered source and the last chezmoi write.
update  Pull into a clean source checkout without applying, then show status.
sync    Check selected changes with Betterleaks. Only --apply writes files.

Paths are exact home-relative names or absolute destination paths.
Git counts use the locally cached upstream. No automatic commit or push.`

type report struct {
	Git     *repository `json:"git"`
	Changes []change    `json:"changes"`
	Checked bool        `json:"checked"`
	Applied []string    `json:"applied,omitempty"`
	Error   string      `json:"error,omitempty"`
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"status"}
	}
	if args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Println(usage)
		return
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprintln(os.Stderr, usage) }
	asJSON := flags.Bool("json", false, "print JSON")
	write := flags.Bool("apply", false, "write checked files")
	dry := flags.Bool("dry-run", false, "check only")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		os.Exit(2)
	}
	var result report
	err := run(client{}, args[0], flags.Args(), *write, *dry, &result)
	if err != nil {
		result.Error = err.Error()
	}
	if *asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	} else {
		result.print()
	}
	if err != nil {
		os.Exit(1)
	}
}

func (r report) print() {
	if g := r.Git; g != nil {
		fmt.Printf("git: upstream=%t (cached) ahead=%d behind=%d dirty=%t conflicted=%t\n", g.Upstream, g.Ahead, g.Behind, g.Dirty, g.Conflicted)
	}
	for _, item := range r.Changes {
		fmt.Printf("%s  %-7s  %s  (%s)\n", item.Status, item.Action, item.Path, item.Reason)
	}
	if r.Error != "" {
		fmt.Fprintln(os.Stderr, "chezmoi-sync:", r.Error)
	} else if len(r.Changes) == 0 {
		fmt.Println("No pending file changes.")
	} else if r.Checked && len(r.Applied) == 0 {
		fmt.Println("Checks passed. Run sync --apply with the same paths to write.")
	}
	for _, path := range r.Applied {
		fmt.Println("verified:", path)
	}
}

func run(c client, command string, paths []string, write, dry bool, result *report) error {
	if (command != "sync" && (write || dry)) || (write && dry) ||
		(command == "update" && len(paths) > 0) ||
		(command != "status" && command != "sync" && command != "update") {
		return errors.New("invalid command or flags, see chezmoi-sync --help")
	}
	cfg, err := c.config()
	if err != nil {
		return err
	}
	result.Git, err = gitStatus(cfg.WorkingTree)
	if err != nil {
		return err
	}
	if result.Git != nil && result.Git.Conflicted {
		return errors.New("resolve Git conflicts before evaluating the source")
	}
	if command == "update" {
		if cfg.Update.Command != "" {
			return errors.New("update requires the default chezmoi update command")
		}
		g := result.Git
		if g == nil || !g.Upstream || g.Dirty || g.Ahead > 0 {
			return errors.New("update needs a clean checkout with an upstream and no unpushed commits")
		}
		if _, err := c.output("update", "--apply=false"); err != nil {
			return err
		}
		return run(c, "status", nil, false, false, result)
	}
	selected := make(map[string]bool)
	for _, path := range paths {
		path = strings.TrimPrefix(filepath.ToSlash(path), "~/")
		if filepath.IsAbs(path) {
			path, err = filepath.Rel(cfg.DestDir, path)
			if err != nil {
				return err
			}
		}
		if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
			return fmt.Errorf("expected a home file: %q", path)
		}
		selected[filepath.ToSlash(filepath.Clean(path))] = true
	}
	result.Changes, err = c.plan(cfg, selected)
	if err != nil || command != "sync" || len(result.Changes) == 0 {
		return err
	}
	if g := result.Git; g != nil && g.Behind > 0 {
		return errors.New("checkout is behind its cached upstream; update and review first")
	}
	return c.sync(cfg, write, result)
}
