// Package e2ee serves the end-to-end encryption identities of private
// chats over REST: signing keys, devices, key packages, device links and
// verifications.
package e2ee

import (
	"context"
	"errors"
	"fmt"

	"go.uber.org/fx"
	"go.uber.org/zap"

	module "busypeople.tech/server/internal/pkg/e2ee"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// ResourceID is the REST resource identifier for the encryption identities.
const ResourceID = "e2ee"

// Module is the fx module for the e2ee resource.
var Module = fx.Module("rest/routes/e2ee",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*module.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the e2ee handlers.
type Resources struct {
	e2ee   E2EE
	logger *zap.Logger
}

// New creates the e2ee resource. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(e E2EE, logger *zap.Logger) *Resources {
	return &Resources{e2ee: e, logger: log.ComponentLogger(logger, "rest", "routes", "e2ee")}
}

// registerRoutes registers the e2ee routes, literal paths before the
// wildcards.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetBackupRoute(server)
	r.RegisterGetBackupPolicyRoute(server)
	r.RegisterPutBackupRoute(server)
	r.RegisterPatchBackupRoute(server)
	r.RegisterDeleteBackupRoute(server)
	r.RegisterPostBackupChunkRoute(server)
	r.RegisterGetBackupChunksRoute(server)
	r.RegisterPostRestoredRoute(server)
	r.RegisterGetIdentityRoute(server)
	r.RegisterPutIdentityRoute(server)
	r.RegisterPostDeviceRoute(server)
	r.RegisterPostClaimRoute(server)
	r.RegisterPostLinkRoute(server)
	r.RegisterGetVerificationsRoute(server)
	r.RegisterGetIdentitiesRoute(server)
	r.RegisterGetUserIdentityRoute(server)
	r.RegisterDeleteDeviceRoute(server)
	r.RegisterPostKeyPackagesRoute(server)
	r.RegisterGetKeyPackagesRoute(server)
	r.RegisterGetLinkRoute(server)
	r.RegisterPutLinkRoute(server)
	r.RegisterPostConsumeLinkRoute(server)
	r.RegisterPutVerificationRoute(server)
	r.RegisterDeleteVerificationRoute(server)
}

// handleErr returns the REST error of a domain error, or wraps an unknown
// one.
func handleErr(ctx context.Context, err error, what string) error {
	loc := locale.Get(ctx)
	invalid := func(name, message string) error {
		e := resterrors.NewInvalidRequest()
		e.FieldError(name, message)
		return e
	}
	switch {
	case errors.Is(err, module.ErrNoIdentity):
		return resterrors.NewNotFound(loc.Get("no encryption identity yet"))
	case errors.Is(err, module.ErrNoSuchUser):
		return resterrors.NewNotFound(loc.Get("user does not exist"))
	case errors.Is(err, module.ErrNoSuchDevice):
		return resterrors.NewNotFound(loc.Get("device does not exist"))
	case errors.Is(err, module.ErrNoSuchLink):
		return resterrors.NewNotFound(loc.Get("device link does not exist or expired"))
	case errors.Is(err, module.ErrInvalidKey):
		return invalid("signing_key", loc.Get("must be an Ed25519 public key"))
	case errors.Is(err, module.ErrInvalidSignature):
		return invalid("signature", loc.Get("the credential is not signed by your signing key"))
	case errors.Is(err, module.ErrInvalidDevice):
		return resterrors.NewInvalidRequest(
			loc.Get("give a device name of up to 100 characters and a credential of up to 4096 bytes"),
		)
	case errors.Is(err, module.ErrTooManyDevices):
		return resterrors.NewConflict(loc.Get("you already have 20 devices; revoke one first"))
	case errors.Is(err, module.ErrInvalidKeyPackages):
		return resterrors.NewInvalidRequest(
			loc.Get("send up to 100 key packages of up to 16 KiB, a device keeping at most 200"),
		)
	case errors.Is(err, module.ErrInvalidLink):
		return resterrors.NewInvalidRequest(loc.Get("give an X25519 public key, and a payload of up to 16 KiB"))
	case errors.Is(err, module.ErrStaleIdentity):
		return resterrors.NewConflict(loc.Get("this identity changed; compare the safety codes again"))
	}
	return backupError(ctx, err, what)
}

// backupError maps the key backup errors to REST errors, or wraps an
// unknown one.
func backupError(ctx context.Context, err error, what string) error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, module.ErrNoBackup):
		return resterrors.NewNotFound(loc.Get("no key backup yet"))
	case errors.Is(err, module.ErrInvalidBackup):
		return resterrors.NewInvalidRequest(
			loc.Get("give both wrapped keys and the password parameters, of up to 1 KiB each, with argon2id"),
		)
	case errors.Is(err, module.ErrBackupChanged):
		e := resterrors.NewConflict(loc.Get("the backup key changed; read the backup again"))
		e.FieldError("version", loc.Get("not the current backup key"))
		return e
	case errors.Is(err, module.ErrInvalidChunk):
		e := resterrors.NewInvalidRequest()
		e.FieldError("chunk", loc.Get("give a chunk of up to 64 KiB"))
		return e
	case errors.Is(err, module.ErrBackupFull):
		return resterrors.NewConflict(loc.Get("the key backup reached 256 MiB"))
	case errors.Is(err, module.ErrNotWorkspaceMember):
		e := resterrors.NewInvalidRequest()
		e.FieldError("workspace", loc.Get("not a workspace you are a member of"))
		return e
	}
	return fmt.Errorf("failed to %s: %w", what, err)
}
