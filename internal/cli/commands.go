package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
)

type options struct {
	dryRun, verbose, absolute, json bool
	code                            int
}

// Run executes a single invocation with the supplied output streams.
func Run(args []string, stdout, stderr io.Writer) int {
	var opts options
	root := newRoot(stdout, stderr, &opts)
	args, err := commandArgs(root, args)
	if err != nil {
		return usageError(stderr, err)
	}
	switch args[0] {
	case "help":
		cmd, rest, err := root.Find(args[1:])
		if err != nil || len(rest) > 0 {
			fmt.Fprintln(stderr, "Usage: chezmoi-sync help [status|update|sync|restore|recover|snapshot|completion]")
			return 2
		}
		if cmd == root {
			fmt.Fprintln(stdout, overview)
			return 0
		}
		cmd.InitDefaultHelpFlag()
		cmd.Help()
		return 0
	case cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
	// Cobra registers the completion protocol during Execute.
	default:
		// Unknown commands have historically produced request errors, including JSON.
		if _, _, err := root.Find(args[:1]); err != nil || args[0] == "" {
			unknown := args[0]
			common := root.PersistentFlags()
			root = opts.requestCommand("unknown", "")
			root.Flags().AddFlagSet(common)
			root.SetOut(stdout)
			root.SetErr(stderr)
			root.SetHelpFunc(func(*cobra.Command, []string) {
				fmt.Fprintln(stderr, "Unknown command:", unknown)
				opts.code = 2
			})
			args = args[1:]
		}
	}
	root.SilenceErrors = true
	root.SilenceUsage = true
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		return usageError(stderr, err)
	}
	return opts.code
}

func usageError(stderr io.Writer, err error) int {
	fmt.Fprintln(stderr, err)
	fmt.Fprintln(stderr, "Run 'chezmoi-sync help' for usage.")
	return 2
}

// Parse only common flags before the command. Cobra's default lookup can
// otherwise forward --apply=true from a parent to a writing subcommand.
func commandArgs(root *cobra.Command, args []string) ([]string, error) {
	// Completion receives unfinished words, not an executable request.
	if len(args) > 0 && (args[0] == cobra.ShellCompRequestCmd || args[0] == cobra.ShellCompNoDescRequestCmd) {
		return args, nil
	}

	// pflag silently drops test.* at any step of a shorthand cluster.
	// Losing the only target would turn a selected sync into a full sync.
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if short, ok := strings.CutPrefix(arg, "-"); ok && strings.HasPrefix(strings.TrimLeft(short, "nvh"), "test.") {
			return nil, fmt.Errorf("unknown flag %q (use -- before a literal path)", arg)
		}
	}

	var names []string
	for cmd := root; ; {
		cmd.InitDefaultHelpFlag()
		cmd.Flags().SetInterspersed(false)
		if err := cmd.ParseFlags(args); err != nil {
			return nil, err
		}
		args = cmd.Flags().Args()
		if help, _ := cmd.Flags().GetBool("help"); help {
			if cmd.ArgsLenAtDash() >= 0 {
				args = nil
			}
			return append([]string{"help"}, append(names, args...)...), nil
		}
		if cmd.ArgsLenAtDash() >= 0 {
			if cmd != root {
				return nil, fmt.Errorf("expected a subcommand before --")
			}
			return append([]string{"status", "--"}, args...), nil
		}
		if len(args) == 0 {
			if cmd == root {
				return []string{"status"}, nil
			}
			return names, nil
		}
		child, _, err := cmd.Find(args[:1])
		if err != nil || child == cmd || !child.HasSubCommands() {
			return append(names, args...), nil
		}
		names = append(names, args[0])
		cmd, args = child, args[1:]
	}
}

func (o *options) commonFlags(cmd *cobra.Command) {
	f := cmd.PersistentFlags()
	f.BoolVarP(&o.dryRun, "dry-run", "n", false, "preview sync or restore")
	f.BoolVarP(&o.verbose, "verbose", "v", false, "show reasons, Git details and snapshots")
	f.BoolVar(&o.json, "json", false, "print JSON")
	f.FuncP("path-style", "p", "display relative or absolute destination paths", func(style string) error {
		if style != "relative" && style != "absolute" {
			return fmt.Errorf("expected relative or absolute")
		}
		o.absolute = style == "absolute"
		return nil
	})
	cmd.RegisterFlagCompletionFunc("path-style", cobra.FixedCompletions([]string{"relative", "absolute"}, cobra.ShellCompDirectiveNoFileComp))
}

func newRoot(stdout, stderr io.Writer, o *options) *cobra.Command {
	root := &cobra.Command{Use: "chezmoi-sync", Long: overview, TraverseChildren: true}
	root.SetOut(stdout)
	root.SetErr(stderr)
	o.commonFlags(root)
	root.AddCommand(
		o.requestCommand("status [path ...]", "Show pending changes"),
		o.requestCommand("update", "Pull and refresh the plan"),
		o.requestCommand("sync [path ...]", "Preview or apply changes"),
		o.requestCommand("recover path", "Check an interrupted write"),
		o.requestCommand("restore <selector>", "Short form of snapshot restore"),
	)
	snapshot := &cobra.Command{Use: "snapshot", Short: "List or restore snapshots", Args: cobra.NoArgs}
	snapshot.AddCommand(o.requestCommand("list", "List snapshots"), o.requestCommand("restore <selector>", "Preview or restore a snapshot"))
	root.AddCommand(snapshot)
	root.InitDefaultCompletionCmd()
	// Cobra otherwise prints help and succeeds for unknown subcommands.
	for _, group := range root.Commands() {
		if group.HasSubCommands() {
			group.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
		}
	}
	root.InitDefaultHelpCmd()
	return root
}

func (o *options) requestCommand(use, short string) *cobra.Command {
	cmd := &cobra.Command{Use: use, Short: short}
	name := cmd.Name()
	req := syncer.Request{Command: name}
	if name == "list" {
		req.Command = "snapshot list"
	}
	cmd.SetHelpTemplate(commandHelp[name] + "\n" + commonHelp + "\n")
	writeFlags(cmd.Flags(), &req)
	if name != "status" && name != "sync" && name != "recover" {
		cmd.ValidArgsFunction = cobra.NoFileCompletions
	}
	cmd.Run = func(cmd *cobra.Command, paths []string) {
		req.Paths = paths
		req.DryRun = o.dryRun
		o.code = execute(req, *o, cmd.OutOrStdout(), cmd.ErrOrStderr())
	}
	return cmd
}

func writeFlags(flags *pflag.FlagSet, req *syncer.Request) {
	// Keep recognized but invalid combinations in syncer's request validation.
	flags.BoolVar(&req.Apply, "apply", false, "confirm writes")
	if req.Command == "restore" {
		flags.BoolVar(&req.Force, "force", false, "discard previewed later edits")
	}
	if req.Command != "restore" && req.Command != "sync" && req.Command != "recover" {
		flags.MarkHidden("apply")
	}
}
