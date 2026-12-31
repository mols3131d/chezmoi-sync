package syncer

import (
	"bytes"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mols3131d/chezmoi-sync/internal/chezmoi"
)

const (
	capture = "re-add"
	deploy  = "apply"
	review  = "review"
)

// Change describes a single pending file and its proposed action.
type Change struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Action string `json:"action"`
	Reason string `json:"reason"`

	Review ReviewInfo `json:"-"`

	chezmoi.Observation `json:"-"`
	base                chezmoi.Entry
}

func (c Client) plan(cfg chezmoi.Config, selected map[string]bool, requireChanges bool) ([]Change, error) {
	files, statuses, err := c.SelectedStatus(cfg.DestDir, selected)
	if err != nil {
		return nil, err
	}
	if requireChanges {
		for path := range selected {
			if _, ok := statuses[path]; !ok {
				return nil, fmt.Errorf("no pending file change for %q", path)
			}
		}
	}
	changes := make([]Change, 0, len(statuses))
	if len(statuses) == 0 {
		return changes, nil
	}
	state, err := c.Baselines()
	if err != nil {
		return nil, err
	}
	for _, path := range slices.Sorted(maps.Keys(statuses)) {
		file, managed := files[path]
		if !managed || (len(selected) > 0 && !selected[path]) {
			return nil, fmt.Errorf("unexpected status for %q", path)
		}
		item := Change{Path: path, Status: statuses[path], Observation: chezmoi.Observation{File: file}, Action: review}
		base, known := state[filepath.ToSlash(file.Absolute)]
		item.base = base
		if err := c.inspect(cfg, &item, known); err != nil {
			return nil, fmt.Errorf("%q: %w", path, err)
		}
		changes = append(changes, item)
	}
	return changes, nil
}

func (c Client) inspect(cfg chezmoi.Config, item *Change, baselineKnown bool) error {
	f := item.File
	switch {
	case item.Status == "??":
		item.Reason = "special entry; not evaluated automatically"
		return nil
	case f.Absolute == "" || item.Status[1] == 'R':
		item.Reason = "special entry; review with chezmoi"
		return nil
	case item.Status[1] == 'D':
		item.Reason = "removal"
		return nil
	case item.Status[0] == 'D':
		item.Reason = "deleted at home"
		return nil
	}
	observed, reason, err := c.Observe(cfg, item.Path, f)
	if err != nil || reason != "" {
		item.Reason = reason
		return err
	}
	item.Action, item.Reason = c.decide(cfg, item, observed, baselineKnown)
	return nil
}

func underExactDirectory(root, source string) bool {
	rel, err := filepath.Rel(root, filepath.Dir(source))
	if err != nil || !filepath.IsLocal(rel) {
		return true
	}
	for part := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
		part = strings.TrimPrefix(strings.TrimPrefix(part, "remove_"), "external_")
		if strings.HasPrefix(part, "exact_") {
			return true
		}
	}
	return false
}

// MM alone does not distinguish a home edit from a two-sided edit.
func (c Client) decide(cfg chezmoi.Config, item *Change, observed chezmoi.FileInspection, baselineKnown bool) (string, string) {
	item.Observation = observed.Observation
	base := item.base
	template := strings.HasSuffix(item.File.SourceAbsolute, ".tmpl")
	permissionsChanged := !chezmoi.SameFileMode(item.HomeMode, base.Mode) || !chezmoi.SameFileMode(item.Mode, base.Mode)
	var deployReason string
	switch {
	case !baselineKnown && item.HomeDigest == "" && item.Status == " A":
		deployReason = "new in source"
	case !baselineKnown || base.Type != "file" || len(base.ContentsSHA256) != 64:
		return review, "no usable baseline"
	case item.HomeDigest == "":
		return review, "deleted at home"
	case item.HomeDigest == item.TargetDigest:
		return review, "metadata change"
	case item.HomeDigest == base.ContentsSHA256 && item.Status == " M":
		deployReason = "source changed"
	case item.TargetDigest != base.ContentsSHA256:
		item.Review.Kind = BothChanged
		return review, "both changed; inspect with chezmoi merge"
	case template:
		if permissionsChanged {
			item.Review.Kind = TemplatePermissions
		} else {
			item.Review = c.templateReview(cfg, *item, observed.RenderMatchesDump)
		}
		return review, "home edit of a template; edit the source template"
	case permissionsChanged:
		return review, "home edit with permission changes"
	case item.Status != "MM":
		return review, "ambiguous status"
	case underExactDirectory(cfg.WorkingTree, item.File.SourceAbsolute):
		return review, "re-add can capture other files under an exact_ directory"
	case item.SourceDigest != item.TargetDigest || len(bytes.TrimSpace(observed.HomeContents)) == 0:
		return review, "home edit needs manual capture"
	default:
		return capture, "home changed"
	}
	if template {
		return review, "template requires manual review"
	}
	return deploy, deployReason
}
