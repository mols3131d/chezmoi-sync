package syncer

import "path/filepath"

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
	return filepath.Clean(item.file.Absolute)
}

// A review stops sync before write preflight. Independently confirm the
// managed mapping and render before suggesting commands for a home edit.
func (c Client) templateReview(cfg config, item Change, rendered targetEntry, target []byte) ReviewInfo {
	source, err := filepath.Rel(cfg.WorkingTree, item.file.SourceAbsolute)
	if err != nil || !filepath.IsLocal(source) || source == "." ||
		item.Status != "MM" || rendered.Contents != string(target) || c.checkMapping(item) != nil {
		return ReviewInfo{Kind: UnconfirmedTemplate}
	}
	return ReviewInfo{Kind: TemplateEdit, Source: filepath.ToSlash(source)}
}
