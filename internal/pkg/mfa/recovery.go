package mfa

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// RecoveryCodesCount is how many recovery codes a set holds.
const RecoveryCodesCount = 10

// recoveryCodeBytes is the randomness of a recovery code (50 bits, written
// as 10 base32 characters).
const recoveryCodeBytes = 7

// NewRecoveryCodes gives a user a new set of recovery codes, returned once,
// and tells them by mail: the old ones stop working. It needs a second factor ([ErrNoFactor]).
func (i *Instance) NewRecoveryCodes(ctx context.Context, user types.IDV7) ([]string, error) {
	has, err := i.HasFactor(ctx, user)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, ErrNoFactor
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	codes, err := i.newRecoveryCodes(ctx, user, tx[0])
	if err != nil {
		return nil, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	i.notify(ctx, user, "recovery_codes", func(usr users.User) (*mailing.Message, error) {
		return mails.MFARecoveryCodes(ctx, usr, types.NullIDV7{})
	})
	return codes, nil
}

// RecoveryCodesLeft counts the recovery codes a user has not used.
func (i *Instance) RecoveryCodesLeft(ctx context.Context, user types.IDV7) (int64, error) {
	n, err := i.db.Read().GetRepository().CountRecoveryCodesLeft(ctx, user)
	if err != nil {
		return 0, db.Error(err)
	}
	return n, nil
}

// newRecoveryCodes replaces the recovery codes of a user in tx.
func (i *Instance) newRecoveryCodes(ctx context.Context, user types.IDV7, tx pgx.Tx) ([]string, error) {
	codes := make([]string, RecoveryCodesCount)
	hashes := make([]string, RecoveryCodesCount)
	for n := range codes {
		code, err := newRecoveryCode()
		if err != nil {
			return nil, err
		}
		codes[n] = code
		hashes[n] = hashToken(normalizeRecoveryCode(code))
	}
	q := i.db.Write().GetRepository().WithTx(tx)
	if err := q.DeleteRecoveryCodesByUser(ctx, user); err != nil {
		return nil, db.Error(err)
	}
	if err := q.InsertRecoveryCodes(
		ctx,
		&repository.InsertRecoveryCodesParams{UserID: user, Hashes: hashes},
	); err != nil {
		return nil, db.Error(err)
	}
	return codes, nil
}

// useRecoveryCode uses up a recovery code of a user, telling whether it
// was one they had not used.
func (i *Instance) useRecoveryCode(ctx context.Context, user types.IDV7, code string) (bool, error) {
	code = normalizeRecoveryCode(code)
	if code == "" {
		return false, nil
	}
	used, err := i.db.Write().
		GetRepository().
		UseRecoveryCode(ctx, &repository.UseRecoveryCodeParams{User: user, CodeHash: hashToken(code)})
	if err != nil {
		return false, db.Error(err)
	}
	return used > 0, nil
}

// newRecoveryCode returns a code written `xxxxx-xxxxx`, lowercase base32.
func newRecoveryCode() (string, error) {
	b := make([]byte, recoveryCodeBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate a recovery code: %w", err)
	}
	s := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:10]
	return s[:5] + "-" + s[5:], nil
}

// normalizeRecoveryCode drops what users may add or change when typing a
// code: case, spaces and dashes.
func normalizeRecoveryCode(code string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, strings.ToLower(strings.TrimSpace(code)))
}
