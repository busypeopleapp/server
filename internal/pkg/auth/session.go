package auth

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// MethodPassword is the sign-in method of a session opened with an email and
// a password.
const MethodPassword Method = "password"

// RestrictedMFAEnrollment restricts a session to enrolling a second factor:
// it was opened in a workspace that requires one, by a user who has none.
const RestrictedMFAEnrollment = "mfa_enrollment"

const sessionCacheTTL = 10 * time.Minute

// Method is how a session was signed in, recorded in `sessions.method`: a
// workspace refuses a session whose method it no longer allows.
type Method string

// CreateSessionParams describes a session to open.
type CreateSessionParams struct {
	User users.User
	// Long asks for a long session.
	Long bool
	// Workspace is where the session is opened; outside any workspace
	// when not valid.
	Workspace types.NullIDV7
	// Method is how the user signed in.
	Method Method
	// MFA tells that the user passed a second factor.
	MFA bool
	// Restricted limits what the session reaches ([RestrictedMFAEnrollment]);
	// empty for none.
	Restricted string
	// Device is what signs in: kept on the session, for the user to tell
	// their sessions apart.
	Device Device
	// AuthenticatedAt is when the user last proved who they are: now when
	// zero. An app session a browser hands over keeps the browser's, so it
	// counts as a recent sign-in no longer than the browser's does.
	AuthenticatedAt time.Time
}

// Device is what a sign-in comes from.
type Device struct {
	// Client is what the client said it is ([ParseClient]).
	Client Client
	// UserAgent is the browser's user agent; cut to 256 bytes.
	UserAgent string
	// IP is where the sign-in came from; its location is looked up and
	// kept with it. Nil when unknown.
	IP net.IP
	// Name is the device's name as its app gave it ([DeviceHeader]);
	// empty when none. Kept cleaned ([CleanDeviceName]).
	Name string
}

// NewDevice reads a sign-in's device from its [ClientHeader],
// [DeviceHeader] and User-Agent headers, and its IP.
func NewDevice(clientHeader, deviceHeader, userAgent string, ip net.IP) Device {
	return Device{
		Client:    ParseClient(clientHeader, userAgent),
		UserAgent: userAgent,
		IP:        ip,
		Name:      ParseDeviceName(deviceHeader),
	}
}

// CreateSession opens a session.
func (i *I) CreateSession(ctx context.Context, params CreateSessionParams, tx ...pgx.Tx) (*repository.Session, error) {
	dur, err := i.GetSessionDuration(ctx, params.Long)
	if err != nil {
		return nil, err
	}
	kind := params.Device.Client.Kind
	if kind == "" {
		kind = ClientKindUnknown
	}
	authenticatedAt := params.AuthenticatedAt
	if authenticatedAt.IsZero() {
		authenticatedAt = time.Now()
	}
	insert := &repository.InsertSessionParams{
		User:            params.User.ID(),
		Expiration:      time.Now().Add(dur),
		Long:            params.Long,
		Workspace:       params.Workspace,
		Method:          string(params.Method),
		Mfa:             params.MFA,
		Restricted:      db.NullString(params.Restricted),
		ClientKind:      kind.String(),
		ClientVersion:   db.NullString(params.Device.Client.Version),
		UserAgent:       TruncateUserAgent(params.Device.UserAgent),
		AuthenticatedAt: authenticatedAt,
		DeviceName:      db.NullString(CleanDeviceName(params.Device.Name)),
	}
	if addr, ok := netip.AddrFromSlice(params.Device.IP); ok {
		insert.Ip = new(addr.Unmap())
		if loc, found := i.geoip.Lookup(params.Device.IP); found {
			insert.Country = db.NullString(loc.Country)
			insert.Region = db.NullString(loc.Region)
			insert.City = db.NullString(loc.City)
		}
	}
	sess, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).InsertSession(ctx, insert)
	if err != nil {
		return nil, err
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelNormal,
		messages.NewSessionStarted(sess.User, sess.ID), publishOptions(tx)...); err != nil {
		return nil, fmt.Errorf("failed to publish the session start: %w", err)
	}
	SessionsCreatedTotal.Inc()
	return sess, nil
}

// MFAPassed records that a session passed a second factor now: it counts
// as a recent sign-in, and an enrollment restriction is lifted.
func (i *I) MFAPassed(ctx context.Context, sessionID types.IDV7, tx ...pgx.Tx) (*repository.Session, error) {
	sess, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).
		UpdateSessionMFAPassed(ctx, sessionID)
	if err != nil {
		return nil, db.Error(err)
	}
	i.cache.Delete(ctx, getSessionCacheKey(sessionID))
	return sess, nil
}

// Reauthenticated records that the user of a session proved who they are
// again now: the session counts as a recent sign-in.
func (i *I) Reauthenticated(ctx context.Context, sessionID types.IDV7, tx ...pgx.Tx) (*repository.Session, error) {
	sess, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).
		UpdateSessionReauthenticated(ctx, sessionID)
	if err != nil {
		return nil, db.Error(err)
	}
	i.cache.Delete(ctx, getSessionCacheKey(sessionID))
	return sess, nil
}

// AuthenticatedAt records that the user of a session proved who they are
// at a given time, elsewhere (a browser that handed its confirmation to
// an app): the session counts as a recent sign-in from then, or from its
// own last one when that is later.
func (i *I) AuthenticatedAt(
	ctx context.Context,
	sessionID types.IDV7,
	at time.Time,
	tx ...pgx.Tx,
) (*repository.Session, error) {
	sess, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).
		UpdateSessionAuthenticatedAt(ctx, &repository.UpdateSessionAuthenticatedAtParams{
			ID: sessionID, AuthenticatedAt: at,
		})
	if err != nil {
		return nil, db.Error(err)
	}
	i.cache.Delete(ctx, getSessionCacheKey(sessionID))
	return sess, nil
}

// RenameSession names an active session, to tell it apart in its user's
// sessions list, or clears its name with an empty one: the user's sockets get a
// sessions.changed frame. A session that is not active gives
// [ErrSessionNotFound].
func (i *I) RenameSession(ctx context.Context, sessionID types.IDV7, name string) (*repository.Session, error) {
	sess, err := i.db.Write().GetRepository().UpdateSessionName(ctx, &repository.UpdateSessionNameParams{
		ID: sessionID, Name: db.NullString(name),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSessionNotFound
	}
	if err != nil {
		return nil, db.Error(err)
	}
	i.cache.Delete(ctx, getSessionCacheKey(sessionID))
	if _, err = i.broker.Publish(
		ctx,
		broker.ChannelNormal,
		messages.NewSessionRenamed(sess.User, sess.ID),
	); err != nil {
		return nil, fmt.Errorf("failed to publish the session's name: %w", err)
	}
	return sess, nil
}

// RecentlyAuthenticated tells whether the user of a session proved who
// they are within [RecentAuthWindow].
func RecentlyAuthenticated(sess *repository.Session, now time.Time) bool {
	return sess != nil && now.Sub(sess.AuthenticatedAt) < RecentAuthWindow
}

// RecentAuthWindow is how long a sign-in or a re-authentication counts as
// recent, for changes to the sign-in factors.
const RecentAuthWindow = 5 * time.Minute

// RefreshSession refreshes a session and returns the generated a new token.
// A deviceName ([ParseDeviceName]) replaces the session's (the user renamed
// their device); empty leaves it as it is.
func (i *I) RefreshSession(
	ctx context.Context,
	sess *repository.Session,
	deviceName string,
	withTX ...pgx.Tx,
) (*repository.Session, string, error) {
	var tx pgx.Tx
	var err error

	shouldCommit := false

	if len(withTX) > 0 {
		tx = withTX[0]
	} else {
		tx, err = i.db.Write().GetConn().Begin(ctx)
		if err != nil {
			return nil, "", fmt.Errorf("failed to create transaction: %w", err)
		}
		defer func(err *error) {
			if *err == nil {
				return
			}
			if errRollback := tx.Rollback(ctx); errRollback != nil {
				i.logger.With(zap.Error(errRollback)).Warn("failed to rollback transaction")
			}
		}(&err)
		shouldCommit = true
	}

	var dur time.Duration

	dur, err = i.GetSessionDuration(ctx, sess.Long)
	if err != nil {
		return nil, "", err
	}
	sess.Expiration = time.Now().Add(dur)

	q := i.db.Write().GetRepository().WithTx(tx)
	newSess, err := q.UpdateSession(ctx, &repository.UpdateSessionParams{
		ID:         sess.ID,
		Expiration: db.FromTime(sess.Expiration),
		DeviceName: db.NullString(CleanDeviceName(deviceName)),
	})
	if err != nil {
		return nil, "", err
	}

	token, err := i.CreateToken(ctx, newSess)
	if err != nil {
		return nil, "", err
	}
	if shouldCommit {
		if errCommit := tx.Commit(ctx); errCommit != nil {
			return nil, "", fmt.Errorf("failed to commit transaction: %w", errCommit)
		}
	}

	// force cache update
	i.cache.Delete(ctx, getSessionCacheKey(newSess.ID))
	sess, err = i.getSession(ctx, newSess.ID)
	if err != nil {
		return nil, "", err
	}

	SessionsRefreshedTotal.Inc()
	return sess, token, nil
}

// DeleteSession signs a session out ([EndReasonSignedOut]). An already
// ended session is left as it is.
func (i *I) DeleteSession(ctx context.Context, sessionID types.IDV7, tx ...pgx.Tx) error {
	row, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).
		UpdateSessionEnded(ctx, &repository.UpdateSessionEndedParams{
			ID: sessionID, EndReason: EndReasonSignedOut.String(),
		})
	if db.IsErrNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = i.endedSessions(ctx, row.User, []types.IDV7{row.ID}, EndReasonSignedOut, tx...); err != nil {
		return err
	}
	return nil
}

// GetSessionDuration returns the session duration based on whether it's a long session or not.
func (i *I) GetSessionDuration(ctx context.Context, long bool) (time.Duration, error) {
	var dur time.Duration
	var err error
	if long {
		dur, err = i.settings.GetDuration(ctx, SettingsCategory, SettingsAuthLongSessionsDuration)
		if err != nil {
			return dur, fmt.Errorf("failed to get session duration: %w", err)
		}
	} else {
		dur, err = i.settings.GetDuration(ctx, SettingsCategory, SettingsAuthShortSessionsDuration)
		if err != nil {
			return dur, fmt.Errorf("failed to get session duration: %w", err)
		}
	}
	return dur, nil
}

func (i *I) getSession(ctx context.Context, id types.IDV7) (*repository.Session, error) {
	sess := &repository.Session{}
	if err := i.cache.Once(
		ctx,
		getSessionCacheKey(id),
		&sess,
		sessionCacheTTL,
		func(ctx context.Context) (any, error) {
			return i.db.Read().GetRepository().SelectSessionByID(ctx, id)
		},
	); err != nil {
		return nil, err
	}
	return sess, nil
}

func getSessionCacheKey(id types.IDV7) string {
	return fmt.Sprintf("session:%s", id.String())
}
