package files

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

// ErrInvalidUploadToken is returned for an upload token that is malformed,
// forged, expired or for a file that changed since.
var ErrInvalidUploadToken = errors.New("invalid upload token")

// uploadTokenPurpose prefixes what an upload token signs, so that its
// signature cannot be taken for another one made with the same secret.
const uploadTokenPurpose = "files.upload:"

// uploadSecretBytes is the length of a generated upload link secret.
const uploadSecretBytes = 48

// UploadToken signs a token that lets whoever holds it send the content
// of a pending file once, without other credentials, until it expires
// (setting files.upload_url_duration). It is bound to the file and to
// the size it declared: the upload is refused past that size. A file
// takes its content once, so the token works once.
func (i *Instance) UploadToken(ctx context.Context, f *File) (string, time.Time, error) {
	if f.Status() != repository.FileStatusPending {
		return "", time.Time{}, ErrNotPending
	}
	secret, err := i.uploadSecret(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	duration, err := i.settings.GetDuration(ctx, settings.FilesCategory, settings.FilesUploadURLDuration)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed to read the upload link duration: %w", err)
	}
	expires := time.Now().Add(duration).Truncate(time.Second)
	payload := strings.Join([]string{
		f.ID().String(),
		strconv.FormatInt(f.DeclaredBytes(), 10),
		strconv.FormatInt(expires.Unix(), 10),
	}, ".")
	token := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.RawURLEncoding.EncodeToString(signUpload(secret, payload))
	return token, expires, nil
}

// UploadWithToken streams the content of the file a token of
// [Instance.UploadToken] names, as [Instance.Upload] does, at most the
// size the file declared. A token that does not check out is
// [ErrInvalidUploadToken]; a file that already has its content is
// [ErrNotPending].
func (i *Instance) UploadWithToken(ctx context.Context, token string, body io.Reader) (*File, error) {
	id, declared, err := i.parseUploadToken(ctx, token)
	if err != nil {
		return nil, err
	}
	f, err := i.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if f.DeclaredBytes() != declared {
		return nil, ErrInvalidUploadToken
	}
	// A declared size of zero still takes one byte, so that the ceiling
	// is never read as "no limit".
	return i.meteredUpload(ctx, id, body, max(declared, 1))
}

// ensureUploadSecret generates the upload link secret when there is none.
func (i *Instance) ensureUploadSecret(ctx context.Context) error {
	secret, err := i.settings.GetString(ctx, settings.FilesCategory, settings.FilesUploadURLSecret)
	if err != nil {
		return fmt.Errorf("failed to read the upload link secret: %w", err)
	}
	if secret != "" {
		return nil
	}
	raw := make([]byte, uploadSecretBytes)
	if _, err = rand.Read(raw); err != nil {
		return fmt.Errorf("failed to generate the upload link secret: %w", err)
	}
	i.logger.Info("no upload link secret found, generating a new one")
	err = i.settings.Set(
		ctx,
		settings.FilesCategory,
		settings.FilesUploadURLSecret,
		base64.RawURLEncoding.EncodeToString(raw),
	)
	if err != nil {
		return fmt.Errorf("failed to store the upload link secret: %w", err)
	}
	return nil
}

// parseUploadToken checks a token's signature and expiry, and returns the
// file and size it is bound to.
func (i *Instance) parseUploadToken(ctx context.Context, token string) (types.IDV7, int64, error) {
	encoded, signature, ok := strings.Cut(token, ".")
	if !ok {
		return types.IDV7{}, 0, ErrInvalidUploadToken
	}
	rawPayload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return types.IDV7{}, 0, ErrInvalidUploadToken
	}
	rawSignature, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil {
		return types.IDV7{}, 0, ErrInvalidUploadToken
	}
	secret, err := i.uploadSecret(ctx)
	if err != nil {
		return types.IDV7{}, 0, err
	}
	payload := string(rawPayload)
	if !hmac.Equal(rawSignature, signUpload(secret, payload)) {
		return types.IDV7{}, 0, ErrInvalidUploadToken
	}
	parts := strings.Split(payload, ".")
	if len(parts) != 3 {
		return types.IDV7{}, 0, ErrInvalidUploadToken
	}
	id, err := types.NewIDV7(parts[0])
	if err != nil {
		return types.IDV7{}, 0, ErrInvalidUploadToken
	}
	declared, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || declared < 0 {
		return types.IDV7{}, 0, ErrInvalidUploadToken
	}
	expires, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || time.Now().After(time.Unix(expires, 0)) {
		return types.IDV7{}, 0, ErrInvalidUploadToken
	}
	return id, declared, nil
}

// uploadSecret is the secret signing upload links; an error when there is
// none yet.
func (i *Instance) uploadSecret(ctx context.Context) ([]byte, error) {
	secret, err := i.settings.GetString(ctx, settings.FilesCategory, settings.FilesUploadURLSecret)
	if err != nil {
		return nil, fmt.Errorf("failed to read the upload link secret: %w", err)
	}
	if secret == "" {
		return nil, errors.New("no upload link secret")
	}
	return []byte(secret), nil
}

// signUpload is the signature of an upload token's payload.
func signUpload(secret []byte, payload string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(uploadTokenPurpose))
	mac.Write([]byte(payload))
	return mac.Sum(nil)
}
