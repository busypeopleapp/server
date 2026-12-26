package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"busypeople.tech/server/internal/pkg/licences"
)

// separator is between two packages in a text file.
var separator = strings.Repeat("=", 80) + "\n"

// CollectGoose lists the modules compiled in goose, which the server image
// ships next to our binaries, sorted.
func CollectGoose(ctx context.Context, root string) ([]licences.Licence, error) {
	reviewed, err := NewReviewed()
	if err != nil {
		return nil, err
	}
	list, err := Modules(ctx, root, []string{"github.com/pressly/goose/v3/cmd/goose"}, reviewed)
	if err != nil {
		return nil, err
	}
	licences.Sort(list)
	return list, Validate(list)
}

// Text is a list as a text file, for the container images.
func Text(list []licences.Licence) string {
	var out strings.Builder
	for _, l := range list {
		out.WriteString(separator)
		fmt.Fprintf(&out, "%s %s\nLicence: %s\n", l.Name, l.Version, l.Licence)
		if l.Source != "" {
			fmt.Fprintf(&out, "Source: %s\n", l.Source)
		}
		if l.Modification != "" {
			fmt.Fprintf(&out, "Changes: %s\n", l.Modification)
		}
		out.WriteString(separator)
		out.WriteByte('\n')
		out.WriteString(strings.TrimSpace(l.Text))
		out.WriteString("\n\n")
	}
	return out.String()
}

// writeImage writes the lists the container images carry in dir.
func writeImage(dir string, shipped, goose []licences.Licence) error {
	//nolint:gosec // Read by everyone in the images.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, list := range map[string][]licences.Licence{"third-party.txt": shipped, "goose.txt": goose} {
		//nolint:gosec // Read by everyone in the images.
		if err := os.WriteFile(filepath.Join(dir, name), []byte(Text(list)), 0o644); err != nil {
			return err
		}
	}
	return nil
}
