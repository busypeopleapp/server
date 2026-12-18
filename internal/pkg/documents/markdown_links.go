package documents

import (
	"context"
	"fmt"
	"strings"

	"busypeople.tech/server/pkg/types"
)

// LinkScheme is the scheme of BusyPeople links in Markdown.
const LinkScheme = "x-busypeople"

// LinkBase is where the BusyPeople links of Markdown point: an instance's
// domain and a workspace. A link reads
// `x-busypeople:<kind>:<domain>:<workspace>:<id>`, the kind being `file`,
// `member`, `group`, `page`, `task`, `project`, `message` or `event` (whose
// id may end with `/<occurrence>`). The zero LinkBase writes short links,
// `<kind>:<id>`, which imports do not read back.
type LinkBase struct {
	Domain    string
	Workspace types.IDV7
}

// LinkBase is the link base of a workspace's pages, on this instance.
func (i *Instance) LinkBase(ctx context.Context, workspace types.IDV7) (LinkBase, error) {
	domain, err := i.workspaces.Domain(ctx)
	if err != nil {
		return LinkBase{}, fmt.Errorf("failed to read the instance's domain: %w", err)
	}
	return LinkBase{Domain: domain, Workspace: workspace}, nil
}

// link is the link to what id names.
func (l LinkBase) link(kind ReferenceKind, id string) string {
	if l.Domain == "" {
		return string(kind) + ":" + id
	}
	return strings.Join([]string{LinkScheme, string(kind), l.Domain, l.Workspace.String(), id}, ":")
}

// target reads a link of this base: its kind and target; false for
// another link, of another instance or workspace included.
func (l LinkBase) target(dest string) (ReferenceKind, string, bool) {
	rest, ok := strings.CutPrefix(dest, LinkScheme+":")
	if !ok || l.Domain == "" {
		return "", "", false
	}
	kind, rest, _ := strings.Cut(rest, ":")
	target, ok := strings.CutPrefix(rest, l.Domain+":"+l.Workspace.String()+":")
	return ReferenceKind(kind), target, ok && target != ""
}

// mdRenderer renders blocks to Markdown, its links under links.
type mdRenderer struct {
	links LinkBase
	// chatMentions writes member mentions `<@user id>`, as chat messages
	// do.
	chatMentions bool
}
