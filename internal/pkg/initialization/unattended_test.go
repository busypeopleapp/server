package initialization_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/initialization"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var (
	appDomainKey = string(settings.FullKey(settings.CommonCategory, settings.CommonAppDomain))
	userColumns  = []string{
		"id",
		"email",
		"password",
		"instance_admin",
		"created_at",
		"updated_at",
		"active",
		"locale",
		"time_zone",
		"kind",
	}
)

// expectSetting expects the read of whether a setting is set.
func expectSetting(m *mocks, full string, set bool) {
	rows := pgxmock.NewRows(settingColumns)
	if set {
		rows.AddRow(full, nil, "string", nil)
	}
	m.read.ExpectQuery("-- name: SelectSetting").WithArgs(full).WillReturnRows(rows)
}

func TestRun_unattendedWhenTheSaaSKeysAreSet(t *testing.T) {
	inst, m := getInstance(t, "")
	m.settings.On("GetString", mock.Anything, saas.SettingsCategory, saas.SettingsPublicKeys).
		Return("MCowBQYDK2VwAyEA", nil).Once()
	expectSetting(m, appDomainKey, true)
	m.callNodes.On("Seed", mock.Anything, []callnodes.InitNode{}).Return(0, nil).Once()

	require.NoError(t, inst.Run(t.Context()))
}

func TestRun_wizardWithoutSaaSKeysNorVariables(t *testing.T) {
	inst, m := getInstance(t, "")
	m.settings.On("GetString", mock.Anything, saas.SettingsCategory, saas.SettingsPublicKeys).
		Return("", nil).Once()
	// No node comes from INIT_CALLS_NODES anymore.
	m.callNodes.On("Seed", mock.Anything, []callnodes.InitNode{}).Return(0, nil).Once()
	// The wizard's first step.
	m.read.ExpectQuery("-- name: SelectUsersInstanceAdmins").WillReturnError(errors.New("down"))

	require.ErrorContains(t, inst.Run(t.Context()), "failed to get administrators")
}

func TestUnattended_byVariables(t *testing.T) {
	for name, cfg := range map[string]initialization.Config{
		"settings":    {Settings: "{}"},
		"admin email": {AdminEmail: "ops@example.test"},
		"storage":     {Storage: "{}"},
		"calls nodes": {CallsNodes: "[]"},
	} {
		t.Run(name, func(t *testing.T) {
			inst, _ := getInstance(t, "")
			inst.Config = cfg

			unattended, err := inst.Unattended(t.Context())
			require.NoError(t, err)
			assert.True(t, unattended)
		})
	}
}

func TestRunUnattended_requiresTheAppDomain(t *testing.T) {
	inst, m := getInstance(t, "")
	inst.Config.Settings = "{}"
	expectSetting(m, appDomainKey, false)

	err := inst.RunUnattended(t.Context())
	require.ErrorIs(t, err, initialization.ErrMissingSetting)
	assert.ErrorContains(t, err, appDomainKey)
}

func TestSeedSettings(t *testing.T) {
	t.Run("writes the unset ones with their types, keeps the set ones", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.Settings = `{
			"common.common.app_domain": "acme.example.test",
			"common.common.insecure_mode": true,
			"mailing.enabled": true,
			"mailing.smtp.port": 2525
		}`
		// In key order, the switches last.
		expectSetting(m, appDomainKey, false)
		m.settings.On("Set", mock.Anything, settings.CommonCategory, settings.CommonAppDomain, "acme.example.test").
			Return(nil).Once()
		expectSetting(m, "common.common.insecure_mode", true)
		expectSetting(m, "mailing.smtp.port", false)
		m.settings.On("Set", mock.Anything, settings.Key("mailing"), settings.Key("smtp.port"), uint16(2525)).
			Return(nil).Once()
		expectSetting(m, "mailing.enabled", false)
		m.settings.On("Set", mock.Anything, settings.Key("mailing"), settings.Key("enabled"), true).
			Return(nil).Once()

		require.NoError(t, inst.SeedSettings(t.Context()))
	})

	for name, value := range map[string]string{
		"not JSON":           `{`,
		"not an object":      `["common.common.app_domain"]`,
		"an unknown setting": `{"common.nope": "x"}`,
		"a key without dot":  `{"nope": "x"}`,
		"an object value":    `{"common.common.app_domain": {"a": 1}}`,
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			inst, _ := getInstance(t, "")
			inst.Config.Settings = value

			require.ErrorIs(t, inst.SeedSettings(t.Context()), initialization.ErrInvalidSettings)
		})
	}

	t.Run("a value of the wrong type is refused", func(t *testing.T) {
		inst, _ := getInstance(t, "")
		inst.Config.Settings = `{"common.common.insecure_mode": "maybe"}`

		require.ErrorIs(t, inst.SeedSettings(t.Context()), initialization.ErrInvalidSettings)
	})

	t.Run("a value the setting refuses", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.Settings = `{"saas.public_keys": "nope"}`
		expectSetting(m, "saas.public_keys", false)
		m.settings.On("Set", mock.Anything, saas.SettingsCategory, saas.SettingsPublicKeys, "nope").
			Return(settings.ErrInvalidValue).Once()

		err := inst.SeedSettings(t.Context())
		require.ErrorIs(t, err, settings.ErrInvalidValue)
		assert.ErrorContains(t, err, "saas.public_keys")
	})
}

func TestCreateNotifiedAdmin(t *testing.T) {
	t.Run("nothing without an email", func(t *testing.T) {
		inst, _ := getInstance(t, "")
		require.NoError(t, inst.CreateNotifiedAdmin(t.Context()))
	})

	t.Run("nothing when an admin exists", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.AdminEmail = "ops@example.test"
		m.read.ExpectQuery("-- name: SelectUsersInstanceAdmins").WillReturnRows(
			pgxmock.NewRows(userColumns).
				AddRow(types.NewIDV7Random(), "admin@test.com", nil, true, time.Now(), time.Now(), true, nil, nil, repository.UserKindPerson),
		)

		require.NoError(t, inst.CreateNotifiedAdmin(t.Context()))
	})

	t.Run("refused while mailing is disabled", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.AdminEmail = "ops@example.test"
		m.read.ExpectQuery("-- name: SelectUsersInstanceAdmins").WillReturnError(pgx.ErrNoRows)
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()

		require.ErrorIs(t, inst.CreateNotifiedAdmin(t.Context()), initialization.ErrMailingDisabled)
	})

	t.Run("creates the admin and queues the recovery mail", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.AdminEmail = " Ops@Example.test "
		id := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectUsersInstanceAdmins").WillReturnError(pgx.ErrNoRows)
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertUser").
			WithArgs("ops@example.test", pgxmock.AnyArg(), true, true, pgxmock.AnyArg(), repository.NullUserKind{}).
			WillReturnRows(pgxmock.NewRows(userColumns).
				AddRow(id, "ops@example.test", nil, true, time.Now(), time.Now(), true, nil, nil, repository.UserKindPerson),
			)
		m.users.On("Get", mock.Anything, id, mock.Anything).Return(testhelpers.GetTestAdminUser(t, id), nil).Once()
		m.auth.On("GetOneTimeToken", mock.Anything, id, "recover", mock.Anything).
			Return("tok", time.Now().Add(time.Hour), nil).Once()
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			return msg.Recipient == id && !msg.Workspace.Valid
		}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()

		require.NoError(t, inst.CreateNotifiedAdmin(t.Context()))
	})

	t.Run("nothing is kept when the mail cannot be queued", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.AdminEmail = "ops@example.test"
		id := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectUsersInstanceAdmins").WillReturnError(pgx.ErrNoRows)
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertUser").
			WithArgs("ops@example.test", pgxmock.AnyArg(), true, true, pgxmock.AnyArg(), repository.NullUserKind{}).
			WillReturnRows(pgxmock.NewRows(userColumns).
				AddRow(id, "ops@example.test", nil, true, time.Now(), time.Now(), true, nil, nil, repository.UserKindPerson),
			)
		m.users.On("Get", mock.Anything, id, mock.Anything).Return(testhelpers.GetTestAdminUser(t, id), nil).Once()
		m.auth.On("GetOneTimeToken", mock.Anything, id, "recover", mock.Anything).
			Return("tok", time.Now().Add(time.Hour), nil).Once()
		m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
			Return(types.IDV7{}, assert.AnError).Once()
		m.write.ExpectRollback()

		require.ErrorIs(t, inst.CreateNotifiedAdmin(t.Context()), assert.AnError)
	})
}

func TestEnsureStorage(t *testing.T) {
	const input = `{"name": " files ", "settings": {"bucket": "acme", "endpoint": "https://s3.example.test", ` +
		`"access_key": "ak", "secret_key": "sk", "use_path_style": true}}`
	s3 := storer.S3Settings{
		Bucket: "acme", Endpoint: "https://s3.example.test", AccessKey: "ak", SecretKey: "sk", UsePathStyle: true,
	}
	created := storage.FromDB(&repository.Storage{ID: types.NewIDV7Random(), Name: "files"})

	t.Run("nothing without the variable", func(t *testing.T) {
		inst, _ := getInstance(t, "")
		require.NoError(t, inst.EnsureStorage(t.Context()))
	})

	t.Run("refuses what POST /storages/s3 would", func(t *testing.T) {
		for _, value := range []string{`{`, `{"name": "files", "nope": 1}`, `{"settings": {"bucket": 3}}`} {
			inst, _ := getInstance(t, "")
			inst.Config.Storage = value
			require.ErrorIs(t, inst.EnsureStorage(t.Context()), initialization.ErrInvalidStorage, value)
		}
	})

	for name, err := range map[string]error{
		"a default storage":                nil,
		"a default storage that is broken": storage.ErrStorageUnavailable,
	} {
		t.Run("keeps "+name, func(t *testing.T) {
			inst, m := getInstance(t, "")
			inst.Config.Storage = input
			m.storage.On("DefaultDriver", mock.Anything).Return(types.NewIDV7Random(), nil, err).Once()

			require.NoError(t, inst.EnsureStorage(t.Context()))
		})
	}

	t.Run("creates it and makes it the default", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.Storage = input
		m.storage.On("DefaultDriver", mock.Anything).Return(types.IDV7{}, nil, storage.ErrNoDefaultStorage).Once()
		m.storage.On("CreateS3", mock.Anything, " files ", s3).Return(created, nil).Once()
		m.storage.On("SetDefault", mock.Anything, created.ID()).Return(nil).Once()

		require.NoError(t, inst.EnsureStorage(t.Context()))
	})

	t.Run("makes the default the one an interrupted run created", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.Storage = input
		m.storage.On("DefaultDriver", mock.Anything).Return(types.IDV7{}, nil, storage.ErrNoDefaultStorage).Once()
		m.storage.On("CreateS3", mock.Anything, " files ", s3).Return(nil, storage.ErrNameAlreadyUsed).Once()
		other := storage.FromDB(&repository.Storage{ID: types.NewIDV7Random(), Name: "files-old"})
		m.storage.On("List", mock.Anything, mock.MatchedBy(func(p storage.ListParams) bool {
			return p.Name != nil && *p.Name == "files"
		})).Return([]*storage.Storage{other, created}, int64(2), nil).Once()
		m.storage.On("SetDefault", mock.Anything, created.ID()).Return(nil).Once()

		require.NoError(t, inst.EnsureStorage(t.Context()))
	})

	t.Run("a bucket the settings cannot reach stops the run", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.Storage = input
		m.storage.On("DefaultDriver", mock.Anything).Return(types.IDV7{}, nil, storage.ErrNoDefaultStorage).Once()
		m.storage.On("CreateS3", mock.Anything, " files ", s3).Return(nil, assert.AnError).Once()

		require.ErrorIs(t, inst.EnsureStorage(t.Context()), assert.AnError)
	})

	t.Run("refuses an unknown type or settings field", func(t *testing.T) {
		for _, value := range []string{
			`{"type": "gcs", "name": "files", "settings": {"bucket": "acme"}}`,
			`{"type": "S3", "name": "files"}`,
			`{"type": "s3", "name": "files", "settings": {"bucket": "acme", "nope": 1}}`,
			`{"type": "azblob", "name": "files", "settings": {"container": "c", "bucket": "acme"}}`,
			`{"type": "azblob", "name": "files", "settings": {"container": 3}}`,
		} {
			inst, _ := getInstance(t, "")
			inst.Config.Storage = value
			require.ErrorIs(t, inst.EnsureStorage(t.Context()), initialization.ErrInvalidStorage, value)
		}
	})

	t.Run("an explicit s3 type creates an S3 storage", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.Storage = `{"type": "s3", "name": " files ", "settings": {"bucket": "acme", ` +
			`"endpoint": "https://s3.example.test", "access_key": "ak", "secret_key": "sk", "use_path_style": true}}`
		m.storage.On("DefaultDriver", mock.Anything).Return(types.IDV7{}, nil, storage.ErrNoDefaultStorage).Once()
		m.storage.On("CreateS3", mock.Anything, " files ", s3).Return(created, nil).Once()
		m.storage.On("SetDefault", mock.Anything, created.ID()).Return(nil).Once()

		require.NoError(t, inst.EnsureStorage(t.Context()))
	})

	t.Run("the azblob type creates an Azure Blob storage", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.Storage = `{"type": "azblob", "name": " files ", "settings": {` +
			`"account_url": "https://acme.blob.core.windows.net/", "container": "files", "account_key": "key"}}`
		az := storer.AzureBlobSettings{
			AccountURL: "https://acme.blob.core.windows.net/", Container: "files", AccountKey: "key",
		}
		m.storage.On("DefaultDriver", mock.Anything).Return(types.IDV7{}, nil, storage.ErrNoDefaultStorage).Once()
		m.storage.On("CreateAzureBlob", mock.Anything, " files ", az).Return(created, nil).Once()
		m.storage.On("SetDefault", mock.Anything, created.ID()).Return(nil).Once()

		require.NoError(t, inst.EnsureStorage(t.Context()))
	})

	t.Run("an azblob storage left by an interrupted run is made the default", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.Storage = `{"type": "azblob", "name": "files", "settings": {` +
			`"account_url": "https://acme.blob.core.windows.net/", "container": "files"}}`
		m.storage.On("DefaultDriver", mock.Anything).Return(types.IDV7{}, nil, storage.ErrNoDefaultStorage).Once()
		m.storage.On("CreateAzureBlob", mock.Anything, "files", mock.Anything).
			Return(nil, storage.ErrNameAlreadyUsed).Once()
		m.storage.On("List", mock.Anything, mock.Anything).Return([]*storage.Storage{created}, int64(1), nil).Once()
		m.storage.On("SetDefault", mock.Anything, created.ID()).Return(nil).Once()

		require.NoError(t, inst.EnsureStorage(t.Context()))
	})

	t.Run("an azblob container the settings cannot reach stops the run", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.Storage = `{"type": "azblob", "name": "files", "settings": {"container": "files"}}`
		m.storage.On("DefaultDriver", mock.Anything).Return(types.IDV7{}, nil, storage.ErrNoDefaultStorage).Once()
		m.storage.On("CreateAzureBlob", mock.Anything, "files", storer.AzureBlobSettings{Container: "files"}).
			Return(nil, assert.AnError).Once()

		require.ErrorIs(t, inst.EnsureStorage(t.Context()), assert.AnError)
	})
}

func TestSeedCallsNodes(t *testing.T) {
	t.Run("gives the nodes listed", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.CallsNodes = `[
			{"kind": "sfu", "name": "calls-1", "url": "wss://sfu.example.test/", "capacity": 100, "key": "bpn_a"},
			{"kind": "turn", "name": "turn-1", "turn_urls": ["turn:turn.example.test"], "capacity": 200, "region": "eu",
				"key": "bpn_b"}
		]`
		m.callNodes.On("Seed", mock.Anything, []callnodes.InitNode{
			{
				Kind: repository.CallNodeKindSfu, Name: "calls-1", URL: "wss://sfu.example.test/", Capacity: 100,
				Key: "bpn_a",
			},
			{
				Kind: repository.CallNodeKindTurn, Name: "turn-1", TURNURLs: []string{"turn:turn.example.test"},
				Region: "eu", Capacity: 200, Key: "bpn_b",
			},
		}).Return(2, nil).Once()

		require.NoError(t, inst.SeedCallsNodes(t.Context()))
	})

	for name, value := range map[string]string{
		"not an array":     `{}`,
		"an unknown field": `[{"kind": "sfu", "address": "wss://sfu.example.test/"}]`,
		"not JSON":         `calls-1`,
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			inst, _ := getInstance(t, "")
			inst.Config.CallsNodes = value
			require.ErrorIs(t, inst.SeedCallsNodes(t.Context()), initialization.ErrInvalidCallsNodes)
		})
	}

	t.Run("stops on an invalid node", func(t *testing.T) {
		inst, m := getInstance(t, "")
		inst.Config.CallsNodes = `[{"kind": "sfu"}]`
		m.callNodes.On("Seed", mock.Anything, mock.Anything).Return(0, callnodes.ErrInvalidName).Once()
		err := inst.SeedCallsNodes(t.Context())
		require.ErrorIs(t, err, callnodes.ErrInvalidName)
		assert.ErrorContains(t, err, "INIT_CALLS_NODES")
	})
}
