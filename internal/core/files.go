package core

import "github.com/Dan6erbond/greenlight/internal/domain"

// FileView is one changed file as the files list shows it: its size, whether
// it is viewed or counts as viewed, and its category.
type FileView struct {
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Deleted   bool   `json:"deleted"`
	Viewed    bool   `json:"viewed"`
	// Considered is why a file that is not viewed counts as viewed (see
	// FileRules.ConsideredViewed); empty when it is viewed or left to view.
	Considered ConsideredReason `json:"considered"`
	// Ignored is true for a file left out of the totals, viewed or not.
	Ignored bool `json:"ignored"`
	// Category is the file's category; nil when it is in none.
	Category *FileCategory `json:"category"`
	// URL is the file's place in the pull request's diff; empty when not known.
	URL string `json:"url"`
}

// FileCategory names a file's category and its colour.
type FileCategory struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

// FileViews describes the files, in their order.
func (r FileRules) FileViews(files []domain.ChangedFile) []FileView {
	considered := map[string]ConsideredReason{}
	for _, c := range r.ConsideredViewed(files) {
		considered[c.File.Path] = c.Reason
	}
	out := make([]FileView, 0, len(files))
	for _, f := range files {
		v := FileView{
			Path: f.Path, Additions: f.Additions, Deletions: f.Deletions, Deleted: f.IsDeleted(),
			Viewed: f.Viewed, Considered: considered[f.Path], Ignored: r.leftOut(f.Path),
		}
		if c, ok := r.categories.info[r.categories.Match(f.Path)]; ok {
			v.Category = &FileCategory{Name: c.Name, Color: c.Color}
		}
		out = append(out, v)
	}
	return out
}
