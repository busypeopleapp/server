package initialization

import (
	"context"
	"fmt"
	"strings"

	"busypeople.tech/server/internal/pkg/workspaces"
)

// CheckWorkspace checks if a workspace exists, and prompts to create one if not.
//
// Workspace-scoped first / last names are mandatory at the domain
// layer, so the bootstrap path prompts for them once and applies the
// same names to every instance admin that is auto-joined to the
// freshly-created workspace. This matches the operator's mental
// model — they typed their identity at the prompt and expect it to
// show up in the new workspace.
func (i *I) CheckWorkspace(ctx context.Context) (bool, error) {
	count, err := i.Workspaces.Count(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to count workspaces: %w", err)
	}

	if count > 0 {
		i.Logger.Info("there is already a workspace, skipping creation")
		return false, nil
	}
	i.Logger.Info("no workspace found, creating one")

	fmt.Fprint(i.Writer, "Workspace name: ")
	name, err := i.Reader.ReadString('\n')
	if err != nil {
		return false, fmt.Errorf("reading workspace name: %w", err)
	}
	name = strings.TrimSpace(name)

	firstName, lastName, err := i.promptAdminName()
	if err != nil {
		return false, err
	}

	ws, err := i.Workspaces.Create(ctx, workspaces.CreateParams{Name: name})
	if err != nil {
		return false, fmt.Errorf("failed to create workspace: %w", err)
	}

	admins, err := i.DB.Read().GetRepository().SelectUsersInstanceAdmins(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to get administrators: %w", err)
	}

	for _, admin := range admins {
		err = i.Workspaces.AddMember(ctx, workspaces.AddMemberParams{
			Workspace: ws.ID(),
			User:      admin.ID,
			Names:     workspaces.MemberNames{FirstName: &firstName, LastName: &lastName},
			Admin:     true,
		})
		if err != nil {
			return false, fmt.Errorf("failed to add admin to workspace: %w", err)
		}
	}

	i.Logger.Info("workspace created")
	return true, nil
}

// promptAdminName reads the first and last name the operator wants
// attached to every instance admin in the new workspace.
func (i *I) promptAdminName() (string, string, error) {
	fmt.Fprint(i.Writer, "Administrator first name: ")
	firstName, err := i.Reader.ReadString('\n')
	if err != nil {
		return "", "", fmt.Errorf("reading administrator first name: %w", err)
	}
	firstName = strings.TrimSpace(firstName)

	fmt.Fprint(i.Writer, "Administrator last name: ")
	lastName, err := i.Reader.ReadString('\n')
	if err != nil {
		return "", "", fmt.Errorf("reading administrator last name: %w", err)
	}
	lastName = strings.TrimSpace(lastName)

	return firstName, lastName, nil
}
