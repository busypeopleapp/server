package e2ee

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/e2ee"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// defaultChunksLimit is the number of chunks listed when the caller asks
// for none in particular.
const defaultChunksLimit = 200

// HandleGetBackup returns the caller's key backup.
func (r *Resources) HandleGetBackup(ctx context.Context, in UserInput) (route.Response, error) {
	b, err := r.e2ee.Backup(ctx, in.User.ID())
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read key backup")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getBackupOutput(b)}, nil
}

// HandleGetBackupPolicy returns what the caller's master password must
// meet.
func (r *Resources) HandleGetBackupPolicy(ctx context.Context, in UserInput) (route.Response, error) {
	p, err := r.e2ee.BackupPolicy(ctx, in.User.ID())
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read master password policy")
	}
	return route.Response{StatusCode: http.StatusOK, Response: PasswordPolicyOutput{
		MinEntropyBits: p.MinEntropyBits, AllowCommon: p.AllowCommon,
	}}, nil
}

// HandlePutBackup sets the caller's backup key.
func (r *Resources) HandlePutBackup(ctx context.Context, in PutBackupInput) (route.Response, error) {
	b, err := r.e2ee.SetBackup(ctx, in.User.ID(), module.BackupParams{
		RecoveryWrap:   in.RecoveryWrap,
		PasswordWrap:   in.PasswordWrap,
		PasswordMethod: in.PasswordMethod,
		PasswordParams: in.PasswordParams,
	})
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "set key backup")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getBackupOutput(b)}, nil
}

// HandlePatchBackup rewraps the caller's backup key with a new master
// password.
func (r *Resources) HandlePatchBackup(ctx context.Context, in PatchBackupInput) (route.Response, error) {
	b, err := r.e2ee.RewrapBackup(ctx, in.User.ID(), module.PasswordWrapParams{
		Version:        in.Version,
		PasswordWrap:   in.PasswordWrap,
		PasswordMethod: in.PasswordMethod,
		PasswordParams: in.PasswordParams,
	})
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "rewrap key backup")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getBackupOutput(b)}, nil
}

// HandleDeleteBackup deletes the caller's key backup.
func (r *Resources) HandleDeleteBackup(ctx context.Context, in UserInput) (http.Header, error) {
	if err := r.e2ee.DeleteBackup(ctx, in.User.ID()); err != nil {
		return nil, handleErr(ctx, err, "delete key backup")
	}
	return nil, nil
}

// HandlePostBackupChunk appends a chunk to the caller's backup.
func (r *Resources) HandlePostBackupChunk(ctx context.Context, in PostBackupChunkInput) (route.Response, error) {
	c, err := r.e2ee.AddBackupChunk(ctx, in.User.ID(), module.ChunkParams{
		Device: in.Device, Version: in.Version, Workspace: in.Workspace, Chunk: in.Chunk,
	})
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "add backup chunk")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: getBackupChunkOutput(c)}, nil
}

// HandleGetBackupChunks lists the caller's backup chunks.
func (r *Resources) HandleGetBackupChunks(ctx context.Context, in GetBackupChunksInput) (route.Response, error) {
	limit := in.Limit
	if limit == 0 {
		limit = defaultChunksLimit
	}
	var after *types.IDV7
	if in.After.Valid {
		after = &in.After.IDV7
	}
	page, err := r.e2ee.BackupChunks(ctx, in.User.ID(), after, limit)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list backup chunks")
	}
	return route.Response{StatusCode: http.StatusOK, Response: BackupChunksOutput{
		List:     slicesteroid.Map(page.Chunks, getBackupChunkOutput),
		Withheld: page.Withheld,
	}}, nil
}

// HandlePostRestored announces a restore of the caller's account.
func (r *Resources) HandlePostRestored(ctx context.Context, in PostRestoredInput) (http.Header, error) {
	if err := r.e2ee.Restored(ctx, in.User.ID(), in.Device); err != nil {
		return nil, handleErr(ctx, err, "announce restore")
	}
	return nil, nil
}

// RegisterGetBackupRoute registers GET /backup.
func (r *Resources) RegisterGetBackupRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/backup", r.HandleGetBackup,
		route.WithResponse(http.StatusOK, &BackupOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The key backup")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get my key backup")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the caller's backup key, wrapped by the recovery key and by the master password, and the size of the backup",
		)),
	)
}

// RegisterGetBackupPolicyRoute registers GET /backup/policy.
func (r *Resources) RegisterGetBackupPolicyRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/backup/policy", r.HandleGetBackupPolicy,
		route.WithResponse(http.StatusOK, &PasswordPolicyOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The master password policy")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get the master password policy")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns what the caller's master password must meet, for their device to check it before wrapping the backup key: the server never sees that password. The minimum entropy is the strictest of the caller's workspaces",
		)),
	)
}

// RegisterPutBackupRoute registers PUT /backup.
func (r *Resources) RegisterPutBackupRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/backup", r.HandlePutBackup,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &BackupOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The key backup")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set my backup key")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Sets the caller's backup key, wrapped twice. A new backup key replaces the previous one at the next version and empties the backup: devices upload their keys again",
		)),
	)
}

// RegisterPatchBackupRoute registers PATCH /backup.
func (r *Resources) RegisterPatchBackupRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/backup", r.HandlePatchBackup,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &BackupOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The key backup")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Change my master password")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Rewraps the backup key of a version with a new master password; the chunks and the recovery key are unchanged",
		)),
	)
}

// RegisterDeleteBackupRoute registers DELETE /backup.
func (r *Resources) RegisterDeleteBackupRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/backup", r.HandleDeleteBackup,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Backup deleted")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete my key backup")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Deletes the caller's key backup and its chunks: losing every device then loses the history",
		)),
	)
}

// RegisterPostBackupChunkRoute registers POST /backup/chunks.
func (r *Resources) RegisterPostBackupChunkRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/backup/chunks", r.HandlePostBackupChunk,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &BackupChunkOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Chunk stored")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add a backup chunk")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Appends a chunk encrypted with the backup key of a version to the caller's backup, from one of their devices, up to 256 MiB in all. A chunk about a workspace's private chats carries that workspace",
		)),
	)
}

// RegisterGetBackupChunksRoute registers GET /backup/chunks.
func (r *Resources) RegisterGetBackupChunksRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/backup/chunks", r.HandleGetBackupChunks,
		route.WithResponse(http.StatusOK, &BackupChunksOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The chunks")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List my backup chunks")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the caller's backup chunks, oldest first. Chunks of workspaces the caller left, or that do not allow restoring private chats, are withheld; the latter are listed",
		)),
	)
}

// RegisterPostRestoredRoute registers POST /backup/restored.
func (r *Resources) RegisterPostRestoredRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPost, "/backup/restored", r.HandlePostRestored,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Restore announced")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Announce a restore")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Tells the caller's contacts that a new device of theirs restored the account from the backup: their private chats get a notice",
		)),
	)
}
