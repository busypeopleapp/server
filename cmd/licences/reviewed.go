package main

import (
	"embed"
	"errors"
	"fmt"
	"path"
	"slices"
)

// reviewedTexts are the texts of the reviewed list.
//
//go:embed reviewed/*.txt
var reviewedTexts embed.FS

// ReviewedLicence is the licence of a package that does not carry its text
// in a file we recognize, read by hand from its README or repository.
type ReviewedLicence struct {
	Name string
	// Version is the one reviewed: another one must be reviewed again.
	Version string
	Licence string
	// File holds the text, in reviewed/.
	File string
	Text string
}

// Reviewed is the reviewed list, which knows the entries that were used.
type Reviewed struct {
	list []ReviewedLicence
	used map[string]bool
}

// NewReviewed reads the reviewed list.
func NewReviewed() (*Reviewed, error) {
	r := &Reviewed{list: slices.Clone(reviewedLicences), used: map[string]bool{}}
	for n := range r.list {
		text, err := reviewedTexts.ReadFile(path.Join("reviewed", r.list[n].File))
		if err != nil {
			return nil, fmt.Errorf("failed to read a reviewed licence: %w", err)
		}
		r.list[n].Text = clean(string(text))
	}
	return r, nil
}

// Get is the reviewed licence of a package's version.
func (r *Reviewed) Get(name, version string) (ReviewedLicence, bool) {
	for _, l := range r.list {
		if l.Name == name && l.Version == version {
			r.used[name+"@"+version] = true
			return l, true
		}
	}
	return ReviewedLicence{}, false
}

// Unused fails when the list has packages that are no longer shipped, or in
// another version.
func (r *Reviewed) Unused() error {
	var errs []error
	for _, l := range r.list {
		if id := l.Name + "@" + l.Version; !r.used[id] {
			errs = append(errs, fmt.Errorf("%s: no longer shipped, remove it from cmd/licences/reviewed.go", id))
		}
	}
	return errors.Join(errs...)
}

// reviewedLicences are the packages whose text we added by hand.
var reviewedLicences = []ReviewedLicence{
	{
		// The LICENSE of its npm package.
		Name: "emojibase-data", Version: "18.0.0", Licence: "MIT", File: "emojibase-data.txt",
	},
	{
		// Its README names the holder and the MIT licence, by a link.
		Name: "format", Version: "0.2.2", Licence: "MIT", File: "format.txt",
	},
	{
		// The LICENSE of the module, which go-licenses does not recognize.
		Name: "github.com/segmentio/asm", Version: "v1.2.1", Licence: "MIT-0", File: "segmentio-asm.txt",
	},
	{
		// Its README names the holder and the Apache licence, by a link.
		Name: "short-unique-id", Version: "5.3.2", Licence: "Apache-2.0", File: "short-unique-id.txt",
	},
	{
		// The LICENSE of its repository, left out of the npm package.
		Name: "toggle-selection", Version: "1.0.6", Licence: "MIT", File: "toggle-selection.txt",
	},
}
