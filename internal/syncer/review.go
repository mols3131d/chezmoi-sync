package syncer

import (
	"path/filepath"

	"github.com/mols3131d/chezmoi-sync/internal/chezmoi"
)

// ReviewInfo augments human output without changing the machine-readable reason.
type ReviewInfo struct {
	Kind   ReviewKind
	Source string // relative to the working tree, including any .chezmoiroot prefix
}

type ReviewKind int

const (
	BothChanged ReviewKind = iota + 1
	TemplateEdit
	UnconfirmedTemplate
	TemplatePermissions
)

// HomeTarget returns the absolute managed destination for a suggested command.
func (item Change) HomeTarget() string {
	return filepath.Clean(item.File.Absolute)
}

// Confirm the managed mapping and render before suggesting commands for a home edit.
func (c Client) templateReview(cfg chezmoi.Config, item Change, renderMatchesDump bool) ReviewInfo {
	source, err := filepath.Rel(cfg.WorkingTree, item.File.SourceAbsolute)
	if err != nil || !filepath.IsLocal(source) || source == "." ||
		item.Status != "MM" || !renderMatchesDump || c.CheckMapping(item.File) != nil {
		return ReviewInfo{Kind: UnconfirmedTemplate}
	}
	return ReviewInfo{Kind: TemplateEdit, Source: filepath.ToSlash(source)}
}
