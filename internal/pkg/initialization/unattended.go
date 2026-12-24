package initialization

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrInvalidSettings is returned when INIT_SETTINGS is not a JSON object
	// of known settings with valid values.
	ErrInvalidSettings = errors.New("invalid INIT_SETTINGS")
	// ErrMissingSetting is returned when an unattended initialization ends
	// without a setting the instance needs.
	ErrMissingSetting = errors.New("missing setting")
	// ErrInvalidStorage is returned when INIT_STORAGE is not the JSON
	// object `POST /storages/s3` takes.
	ErrInvalidStorage = errors.New("invalid INIT_STORAGE")
	// ErrInvalidCallsNodes is returned when INIT_CALLS_NODES is not a JSON
	// array of valid nodes.
	ErrInvalidCallsNodes = errors.New("invalid INIT_CALLS_NODES")
	// ErrMailingDisabled is returned when INIT_ADMIN_EMAIL is set but no
	// mail can be sent to the admin.
	ErrMailingDisabled = errors.New("mailing is disabled")
)

// maxStoragesNamed is the most storages read to find one by name: the
// name filter is a partial match.
const maxStoragesNamed = 100

// Run initializes the instance: unattended when one of the INIT_*
// variables is set, or a SaaS manages the instance; with the interactive
// wizard otherwise.
func (i *I) Run(ctx context.Context) error {
	unattended, err := i.Unattended(ctx)
	if err != nil {
		return err
	}
	if unattended {
		return i.RunUnattended(ctx)
	}
	// Without INIT_CALLS_NODES here: no node comes from it anymore.
	if err = i.SeedCallsNodes(ctx); err != nil {
		return err
	}
	for _, step := range []func(context.Context) (bool, error){
		i.CheckAdministrator,
		i.CheckWorkspace,
		i.CheckSettings,
	} {
		cont, errStep := step(ctx)
		if errStep != nil {
			return errStep
		}
		if !cont {
			break
		}
	}
	return nil
}

// Unattended tells whether the initialization runs without prompts: when
// INIT_SETTINGS, INIT_STORAGE, INIT_CALLS_NODES or INIT_ADMIN_EMAIL is set,
// or a SaaS manages the instance (its public keys are set), as no one
// answers prompts there.
func (i *I) Unattended(ctx context.Context) (bool, error) {
	if i.Config.Settings != "" || i.Config.Storage != "" || i.Config.CallsNodes != "" || i.Config.AdminEmail != "" {
		return true, nil
	}
	keys, err := i.Settings.GetString(ctx, saas.SettingsCategory, saas.SettingsPublicKeys)
	if err != nil {
		return false, fmt.Errorf("failed to read the SaaS public keys: %w", err)
	}
	return strings.TrimSpace(keys) != "", nil
}

// RunUnattended writes the settings of INIT_SETTINGS that are still unset,
// checks that the app domain is set, creates the default storage of
// INIT_STORAGE when there is none, the nodes of INIT_CALLS_NODES that are
// missing, then the admin of INIT_ADMIN_EMAIL when there is none. It creates no workspace: a SaaS
// puts them, or an instance admin creates them.
func (i *I) RunUnattended(ctx context.Context) error {
	if err := i.SeedSettings(ctx); err != nil {
		return err
	}
	set, err := i.isSettingSet(ctx, settings.CommonCategory, settings.CommonAppDomain)
	if err != nil {
		return err
	}
	if !set {
		return fmt.Errorf("%w: %s, add it to INIT_SETTINGS", ErrMissingSetting,
			settings.FullKey(settings.CommonCategory, settings.CommonAppDomain))
	}
	if err = i.EnsureStorage(ctx); err != nil {
		return err
	}
	if err = i.SeedCallsNodes(ctx); err != nil {
		return err
	}
	return i.CreateNotifiedAdmin(ctx)
}

// SeedSettings writes the settings of INIT_SETTINGS that are still unset,
// by full key, through the settings handler: validated, audited and
// published as instance admins' changes are. One already set is left
// alone, as an instance admin may have changed it since. They are written
// in key order, the switches (keys ending in `enabled`) last: a switch's
// validator may require the settings it turns on (metrics.enabled needs
// metrics.server_listen).
func (i *I) SeedSettings(ctx context.Context) error {
	if i.Config.Settings == "" {
		return nil
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal([]byte(i.Config.Settings), &values); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidSettings, err)
	}
	fullKeys := make([]string, 0, len(values))
	for k := range values {
		fullKeys = append(fullKeys, k)
	}
	slices.SortFunc(fullKeys, func(a, b string) int {
		return cmp.Or(cmp.Compare(seedRank(a), seedRank(b)), cmp.Compare(a, b))
	})
	for _, full := range fullKeys {
		if err := i.seedSetting(ctx, full, values[full]); err != nil {
			return err
		}
	}
	return nil
}

// EnsureStorage creates the storage of INIT_STORAGE and makes it the
// default, while the instance has no default storage: workspaces store
// their files there. Its `type` is `s3` (the default) or `azblob`. Its
// settings are checked against the bucket or container first. A storage of
// that name left by an interrupted run is made the default.
func (i *I) EnsureStorage(ctx context.Context) error {
	if i.Config.Storage == "" {
		return nil
	}
	var in struct {
		Type     string          `json:"type"`
		Name     string          `json:"name"`
		Settings json.RawMessage `json:"settings"`
	}
	if err := decodeStrict([]byte(i.Config.Storage), &in); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidStorage, err)
	}
	create, err := i.storageCreator(in.Type, in.Settings)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidStorage, err)
	}

	_, _, err = i.Storage.DefaultDriver(ctx)
	if err == nil || errors.Is(err, storage.ErrStorageUnavailable) {
		i.Logger.Info("there is already a default storage, skipping creation")
		return nil
	}
	if !errors.Is(err, storage.ErrNoDefaultStorage) {
		return fmt.Errorf("failed to read the default storage: %w", err)
	}

	s, err := create(ctx, in.Name)
	if errors.Is(err, storage.ErrNameAlreadyUsed) {
		s, err = i.storageNamed(ctx, strings.TrimSpace(in.Name))
	}
	if err != nil {
		return fmt.Errorf("failed to create the storage: %w", err)
	}
	if err = i.Storage.SetDefault(ctx, s.ID()); err != nil {
		return fmt.Errorf("failed to make the storage the default: %w", err)
	}
	i.Logger.Info("default storage created", zap.String("name", s.Name()))
	return nil
}

// SeedCallsNodes registers the SFU and TURN servers of INIT_CALLS_NODES that
// are missing, and keeps those that exist (same name or same key) as they
// are. Without the variable, it only records that no node comes from it. An
// invalid list registers none.
func (i *I) SeedCallsNodes(ctx context.Context) error {
	var in []struct {
		Kind     repository.CallNodeKind `json:"kind"`
		Name     string                  `json:"name"`
		URL      string                  `json:"url"`
		TURNURLs []string                `json:"turn_urls"`
		Region   string                  `json:"region"`
		Capacity int32                   `json:"capacity"`
		Key      string                  `json:"key"`
	}
	if err := decodeStrict([]byte(i.Config.CallsNodes), &in); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCallsNodes, err)
	}
	nodes := make([]callnodes.InitNode, len(in))
	for j, n := range in {
		nodes[j] = callnodes.InitNode(n)
	}
	created, err := i.CallNodes.Seed(ctx, nodes)
	if err != nil {
		return fmt.Errorf("failed to register the nodes of INIT_CALLS_NODES: %w", err)
	}
	if created > 0 {
		i.Logger.Info("call nodes registered", zap.Int("count", created))
	}
	return nil
}

// CreateNotifiedAdmin creates the instance admin of INIT_ADMIN_EMAIL,
// without a password, and queues the mail of a recovery link for them to
// choose one, in one transaction. Nothing happens without the variable, or
// when an instance admin exists. Mailing must be enabled: the admin could
// never sign in otherwise.
func (i *I) CreateNotifiedAdmin(ctx context.Context) error {
	if i.Config.AdminEmail == "" {
		return nil
	}
	admins, err := i.DB.Read().GetRepository().SelectUsersInstanceAdmins(ctx)
	if err != nil && !db.IsErrNotFound(err) {
		return fmt.Errorf("failed to get administrators: %w", err)
	}
	if len(admins) > 0 {
		i.Logger.Info("there is already instance administrators, skipping creation")
		return nil
	}
	if !i.Mailing.Enabled(ctx) {
		return fmt.Errorf("%w: set the mailing settings in INIT_SETTINGS to create the admin", ErrMailingDisabled)
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.DB, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.Logger)

	row, err := repository.QWithOptionalTX(i.DB.Write().GetRepository(), tx...).
		InsertUser(ctx, &repository.InsertUserParams{
			Email:         strings.ToLower(strings.TrimSpace(i.Config.AdminEmail)),
			InstanceAdmin: true,
			Active:        true,
		})
	if err != nil {
		return fmt.Errorf("failed to create administrator: %w", err)
	}
	usr, err := i.Users.Get(ctx, row.ID, tx...)
	if err != nil {
		return fmt.Errorf("failed to get the administrator: %w", err)
	}
	msg, err := mails.AccountRecover(ctx, i.Auth, usr, types.NullIDV7{}, nil, tx...)
	if err != nil {
		return fmt.Errorf("failed to generate the recovery mail: %w", err)
	}
	if _, err = i.Mailing.NewMail(ctx, msg, tx...); err != nil {
		return fmt.Errorf("failed to queue the recovery mail: %w", err)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	i.Logger.Info("instance administrator created, recovery mail queued")
	return nil
}

// storageNamed finds the storage named `name`.
func (i *I) storageNamed(ctx context.Context, name string) (*storage.Storage, error) {
	found, _, err := i.Storage.List(ctx, storage.ListParams{Name: &name, Limit: maxStoragesNamed})
	if err != nil {
		return nil, err
	}
	for _, s := range found {
		if s.Name() == name {
			return s, nil
		}
	}
	return nil, storage.ErrNameAlreadyUsed
}

// seedSetting writes one setting of INIT_SETTINGS while it is unset.
// seedRank orders the settings of INIT_SETTINGS: the switches (a last
// segment of `enabled`) after the others.
func seedRank(full string) int {
	if strings.HasSuffix(full, ".enabled") {
		return 1
	}
	return 0
}

func (i *I) seedSetting(ctx context.Context, full string, raw json.RawMessage) error {
	category, key, err := settings.SplitKey(settings.Key(full))
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrInvalidSettings, full, err)
	}
	specs, err := settings.GetSpecs(category, key)
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrInvalidSettings, full, err)
	}
	text, err := settingText(raw)
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrInvalidSettings, full, err)
	}
	_, _, parse, err := settings.ParseValue(specs.Default)
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrInvalidSettings, full, err)
	}
	value, err := parse(text)
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrInvalidSettings, full, err)
	}
	set, err := i.isSettingSet(ctx, category, key)
	if err != nil {
		return err
	}
	if set {
		i.Logger.Info("setting already set, kept", zap.String("key", full))
		return nil
	}
	if err = i.Settings.Set(ctx, category, key, value); err != nil {
		return fmt.Errorf("failed to set %s: %w", full, err)
	}
	i.Logger.Info("setting set", zap.String("key", full))
	return nil
}

// settingText is the text of a setting value given in JSON: a string as
// it is, a number or a boolean as written.
func settingText(raw json.RawMessage) (string, error) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	switch v.(type) {
	case bool, float64:
		return string(bytes.TrimSpace(raw)), nil
	default:
		return "", errors.New("not a string, a number nor a boolean")
	}
}

// storageCreator decodes the settings of an INIT_STORAGE type, and gives
// what creates such a storage.
func (i *I) storageCreator(
	typ string,
	raw json.RawMessage,
) (func(ctx context.Context, name string) (*storage.Storage, error), error) {
	switch typ {
	case "", "s3":
		var s storer.S3Settings
		if err := decodeStrict(raw, &s); err != nil {
			return nil, fmt.Errorf("settings: %w", err)
		}
		return func(ctx context.Context, name string) (*storage.Storage, error) {
			return i.Storage.CreateS3(ctx, name, s) //nolint:wrapcheck // wrapped by EnsureStorage
		}, nil
	case "azblob":
		var s storer.AzureBlobSettings
		if err := decodeStrict(raw, &s); err != nil {
			return nil, fmt.Errorf("settings: %w", err)
		}
		return func(ctx context.Context, name string) (*storage.Storage, error) {
			return i.Storage.CreateAzureBlob(ctx, name, s) //nolint:wrapcheck // wrapped by EnsureStorage
		}, nil
	default:
		return nil, fmt.Errorf("type %q is neither s3 nor azblob", typ)
	}
}

// decodeStrict decodes JSON, refusing unknown fields. Empty is an empty
// object.
func decodeStrict(raw []byte, v any) error {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v) //nolint:wrapcheck // wrapped by the callers
}
