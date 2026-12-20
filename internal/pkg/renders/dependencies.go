package renders

import (
	"context"

	"busypeople.tech/server/internal/pkg/mermaid"
)

// Mermaid draws Mermaid diagrams with mermaid-cli.
type Mermaid interface {
	Binary(ctx context.Context) (string, error)
	Render(ctx context.Context, source string, opts mermaid.Options) ([]byte, error)
}

// Screenshots takes screenshots of HTML pages, through Gotenberg.
type Screenshots interface {
	Enabled(ctx context.Context) bool
	HTMLToPNG(ctx context.Context, page []byte, width int) ([]byte, error)
}
