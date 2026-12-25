// Package initialization is the initialization module.
package initialization

import (
	"bufio"
	"context"
	"io"
	"os"

	"go.uber.org/fx"
	"go.uber.org/zap"
	"golang.org/x/term"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// Module is the fx module for the initialization.
var Module = fx.Module("initialization",
	fx.Provide(
		newConfig,
		fx.Annotate(
			New,
			fx.From(
				new(*auth.I),
				new(*callnodes.Instance),
				new(*mailing.Instance),
				new(*settings.Instance),
				new(*storage.Instance),
				new(*users.Instance),
				new(*workspaces.Instance),
			),
		),
	),
	fx.Invoke(registerHooks),
)

// PromptPasswordFunc is a function that reads a password from a file descriptor.
type PromptPasswordFunc func(fd int) ([]byte, error)

// I is the initialization module instance.
type I struct {
	Auth           Auth
	CallNodes      CallNodes
	Config         Config
	DB             db.Handler
	Logger         *zap.Logger
	Mailing        Mailing
	PromptPassword PromptPasswordFunc
	Reader         *bufio.Reader
	Settings       Settings
	Shutdown       fx.Shutdowner
	Storage        Storage
	Users          Users
	Workspaces     Workspaces
	Writer         io.Writer
	readerFD       int
}

// New creates the initialization module instance.
func New(
	authH Auth,
	callNodesH CallNodes,
	mailingH Mailing,
	settingsH Settings,
	storageH Storage,
	usersH Users,
	workspacesH Workspaces,
	cfg Config,
	dbH db.Handler,
	logger *zap.Logger,
	shutdown fx.Shutdowner,
) *I {
	return &I{
		Auth:           authH,
		CallNodes:      callNodesH,
		Config:         cfg,
		DB:             dbH,
		Logger:         log.ComponentLogger(logger, "initialization"),
		Mailing:        mailingH,
		Settings:       settingsH,
		Shutdown:       shutdown,
		Storage:        storageH,
		Users:          usersH,
		Workspaces:     workspacesH,
		Reader:         bufio.NewReader(os.Stdin),
		Writer:         os.Stdout,
		PromptPassword: term.ReadPassword,
		readerFD:       stdinFD,
	}
}

// registerHooks wires the initialization steps into the application lifecycle.
func registerHooks(lc fx.Lifecycle, i *I) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if err := i.Run(ctx); err != nil {
				return err
			}
			return i.Shutdown.Shutdown()
		},
	})
}

// PasswordFD returns the file descriptor used for password prompts.
func (i *I) PasswordFD() int {
	return i.readerFD
}
