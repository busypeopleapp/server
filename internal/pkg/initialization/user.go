package initialization

import (
	"context"
	"fmt"
	"strings"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

// CheckAdministrator checks if an instance admin exists, and prompts to create one if not.
func (i *I) CheckAdministrator(ctx context.Context) (bool, error) {
	admins, err := i.DB.Read().GetRepository().SelectUsersInstanceAdmins(ctx)
	if err != nil && !db.IsErrNotFound(err) {
		return false, fmt.Errorf("failed to get administrators: %w", err)
	}

	if len(admins) > 0 {
		i.Logger.Info("there is already instance administrators, skipping creation")
		return false, nil
	}
	i.Logger.Info("no instance administrator, creating one")

	email, password, err := i.promptCredentials()
	if err != nil {
		return false, fmt.Errorf("failed to read credentials: %w", err)
	}

	hash, err := auth.CryptPassword(password)
	if err != nil {
		return false, fmt.Errorf("failed to hash password: %w", err)
	}

	_, err = i.DB.Write().GetRepository().InsertUser(ctx, &repository.InsertUserParams{
		Email:         email,
		Password:      db.FromString(hash),
		InstanceAdmin: true,
		Active:        true,
	})
	if err != nil {
		return false, fmt.Errorf("failed to create administrator: %w", err)
	}

	i.Logger.Info("instance administrator created")
	return true, nil
}

func (i *I) promptCredentials() (string, string, error) {
	fmt.Fprint(i.Writer, "Email: ")
	email, err := i.Reader.ReadString('\n')
	if err != nil {
		return "", "", fmt.Errorf("reading email: %w", err)
	}
	email = strings.TrimSpace(email)

	fmt.Fprint(i.Writer, "Password: ")
	pw, err := i.PromptPassword(i.PasswordFD())
	fmt.Fprintln(i.Writer)
	if err != nil {
		return "", "", fmt.Errorf("reading password: %w", err)
	}

	return email, string(pw), nil
}
