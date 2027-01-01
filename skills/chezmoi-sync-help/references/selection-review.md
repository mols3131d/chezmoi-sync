# Selection and review

- A successful `status` with no output means there are no pending changes for the selection. `status` accepts an unchanged managed file, but `sync` rejects an explicit selection if any named file has no pending change. Check the selected paths with `status` before retrying.
- For a file marked `review`, inspect the reported reason before deciding what to keep. A conflict, template edit, or deletion may need manual work in chezmoi rather than a retry with `--apply`.
- Review a blank home edit before capturing it. An ordinary source containing only whitespace tells chezmoi to remove the destination. Use the `empty_` attribute on the source if you intend to keep the file.
