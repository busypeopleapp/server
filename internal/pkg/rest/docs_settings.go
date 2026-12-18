package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
)

// Instance settings of the API documentation, in the common category. They
// apply without a restart.
const (
	// SettingSpecsEnabled (common.specs_enabled) serves the OpenAPI
	// specifications at /specs.
	// Setting type: bool.
	SettingSpecsEnabled settings.Key = "specs_enabled"
	// SettingSwaggerEnabled (common.swagger_enabled) serves the Swagger UI
	// at /swagger; it needs the specifications it reads, so it can only be
	// turned on while SettingSpecsEnabled is.
	// Setting type: bool.
	SettingSwaggerEnabled settings.Key = "swagger_enabled"
)

var (
	// errSwaggerNeedsSpecs refuses turning on Swagger while the
	// specifications are not served.
	errSwaggerNeedsSpecs = errors.New("the Swagger UI needs the OpenAPI specifications: turn them on first")
	// errSpecsUsedBySwagger refuses turning off the specifications while
	// Swagger is served.
	errSpecsUsedBySwagger = errors.New("the Swagger UI reads the OpenAPI specifications: turn it off first")
)

// Settings reads the instance settings of the server.
type Settings interface {
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
}

// Broker tells the server about instance settings changes.
type Broker interface {
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
}

// ReloadDocs reads whether the OpenAPI specifications and the Swagger UI
// are served.
func (s *Server) ReloadDocs(ctx context.Context, st Settings) error {
	specs, err := st.GetBool(ctx, settings.CommonCategory, SettingSpecsEnabled, true)
	if err != nil {
		return fmt.Errorf("failed to read whether the OpenAPI specifications are served: %w", err)
	}
	swagger, err := st.GetBool(ctx, settings.CommonCategory, SettingSwaggerEnabled, true)
	if err != nil {
		return fmt.Errorf("failed to read whether Swagger is served: %w", err)
	}
	if s.specsEnabled.Swap(specs) != specs {
		s.logger.Info("OpenAPI specifications", zap.Bool("served", specs))
	}
	if s.swaggerEnabled.Swap(swagger) != swagger {
		s.logger.Info("swagger UI", zap.Bool("served", swagger))
	}
	return nil
}

// docsSettingsHandler is the name of the broker handler following the
// documentation settings.
const docsSettingsHandler = "reload API documentation on settings update"

// registerDocsHooks reads the documentation settings at start, and follows
// their changes.
func registerDocsHooks(lc fx.Lifecycle, s *Server, st Settings, b Broker) {
	keys := map[string]bool{
		string(settings.FullKey(settings.CommonCategory, SettingSpecsEnabled)):   true,
		string(settings.FullKey(settings.CommonCategory, SettingSwaggerEnabled)): true,
	}
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if err := s.ReloadDocs(ctx, st); err != nil {
				s.logger.Warn("failed to read the API documentation settings", zap.Error(err))
			}
			return b.RegisterHandler(docsSettingsHandler, broker.ChannelSettings, messages.TypeSettingUpdated,
				func(ctx context.Context, _ pgx.Tx, env *messages.Envelope) error {
					msg, err := messages.FromEnvelope[*messages.SettingUpdated](env)
					if err != nil {
						return err
					}
					if !keys[msg.Key] {
						return nil
					}
					if err = s.ReloadDocs(ctx, st); err != nil {
						s.logger.Warn("failed to apply the API documentation settings", zap.Error(err))
					}
					return nil
				})
		},
		OnStop: func(context.Context) error {
			b.UnregisterHandler(docsSettingsHandler, broker.ChannelSettings, messages.TypeSettingUpdated)
			return nil
		},
	})
}

func init() {
	if err := settings.Register(
		settings.RegisterParams{
			Key:      SettingSpecsEnabled,
			Category: settings.CommonCategory,
			Default:  false,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "OpenAPI specifications"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Serve the OpenAPI specifications of the API at /specs",
			),
			Validator: func(ctx context.Context, st *settings.Instance, value any) error {
				if on, _ := value.(bool); on {
					return nil
				}
				swagger, err := st.GetBool(ctx, settings.CommonCategory, SettingSwaggerEnabled, true)
				if err != nil {
					return fmt.Errorf("failed to read whether Swagger is served: %w", err)
				}
				if swagger {
					return errSpecsUsedBySwagger
				}
				return nil
			},
		},
		settings.RegisterParams{
			Key:      SettingSwaggerEnabled,
			Category: settings.CommonCategory,
			Default:  false,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Swagger UI"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Serve the Swagger UI at /swagger; it needs the OpenAPI specifications turned on",
			),
			Validator: func(ctx context.Context, st *settings.Instance, value any) error {
				if on, _ := value.(bool); !on {
					return nil
				}
				specs, err := st.GetBool(ctx, settings.CommonCategory, SettingSpecsEnabled, true)
				if err != nil {
					return fmt.Errorf("failed to read whether the OpenAPI specifications are served: %w", err)
				}
				if !specs {
					return errSwaggerNeedsSpecs
				}
				return nil
			},
		},
	); err != nil {
		panic(err)
	}
}
