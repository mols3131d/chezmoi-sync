# Review a home edit to a rendered template

When `status` reports a home edit to a template, sync leaves the home file, source template and baseline unchanged. The `MM` code alone can also indicate a conflict. Check the review reason first.

Use `chezmoi-sync status -v` or select one file with `chezmoi-sync status PATH`. When the mapping and rendering can be confirmed, the review steps show the template path relative to the working tree and commands for the home file. The commands use POSIX quoting on Unix and PowerShell quoting on Windows. Otherwise, inspect the template manually.

If you edited `~/.gitconfig` in a POSIX shell, use the home path for each command:

1. Find the template with `chezmoi source-path -- ~/.gitconfig`.
2. Run `chezmoi diff --reverse -- ~/.gitconfig` to see your edits against the rendered output.
3. To keep an edit, use `chezmoi edit --apply=false --watch=false -- ~/.gitconfig` to update the template without applying it on save or exit. Run the diff again to check the result.

To preview a different pending change, select just that file. For example, if `.bashrc` is marked `apply` or `re-add`, run `chezmoi-sync sync --dry-run -- .bashrc` to check it separately.
