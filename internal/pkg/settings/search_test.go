package settings_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Search(t *testing.T) {
	key := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
	require.NoError(t, settings.Register(settings.RegisterParams{
		Key:         key,
		Category:    testCategory,
		Title:       "a title",
		Default:     "default_val",
		Description: "test setting",
	}))

	loc := i18n.DefaultLocale

	mockGetSettingsEmpty := func(t testing.TB, m *mocks) {
		t.Helper()
		m.read.ExpectQuery("-- name: SelectSettings").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{
				"key", "value", "type", "updated_at",
			}))
	}

	mockGetSettingsWithKey := func(t testing.TB, m *mocks, k settings.Key, value string) {
		t.Helper()
		m.read.ExpectQuery("-- name: SelectSettings").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{
				"key", "value", "type", "updated_at",
			}).AddRow(
				"test."+string(k), db.FromString(value), repository.SettingTypeString,
				db.FromTime(time.Now()),
			))
	}

	t.Run("happy path no filter", func(t *testing.T) {
		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		res, total, _, err := i.Search(t.Context(), loc, nil, "", false, 0, 2000)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, total, int64(1))

		var found *settings.Setting
		for _, settings := range res {
			for _, s := range settings {
				if s.Key == key {
					found = s
					break
				}
			}
		}
		require.NotNil(t, found)
		assert.Equal(t, "default_val", found.Value)
	})

	t.Run("happy path with key filter", func(t *testing.T) {
		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		keyStr := string(key)
		partial := keyStr[24:]

		res, total, _, err := i.Search(t.Context(), loc, nil, partial, false, 0, 2000)
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, res[testCategory], 1)
		assert.Equal(t, key, res[testCategory][0].Key)
	})

	t.Run("no match with filter", func(t *testing.T) {
		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		res, total, _, err := i.Search(t.Context(), loc, nil, "zzzzzz_nonexistent_zzzzz", false, 0, 2000)
		require.NoError(t, err)
		assert.Equal(t, int64(0), total)
		assert.Nil(t, res)
	})

	t.Run("offset beyond results returns total", func(t *testing.T) {
		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		keyStr := string(key)
		partial := keyStr[24:]

		res, total, _, err := i.Search(t.Context(), loc, nil, partial, false, 999999, 20)
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		assert.Nil(t, res)
	})

	t.Run("only modified returns only DB settings", func(t *testing.T) {
		i, mocks := getInstance(t)
		mockGetSettingsWithKey(t, mocks, key, "modified_val")

		res, total, _, err := i.Search(t.Context(), loc, nil, "", true, 0, 2000)
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, res[testCategory], 1)
		assert.Equal(t, key, res[testCategory][0].Key)
		assert.Equal(t, "modified_val", res[testCategory][0].Value)
	})

	t.Run("only modified with null value uses default", func(t *testing.T) {
		i, mocks := getInstance(t)
		mocks.read.ExpectQuery("-- name: SelectSettings").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{
				"key", "value", "type", "updated_at",
			}).AddRow(
				"test."+string(key), pgtype.Text{}, repository.SettingTypeString,
				db.FromTime(time.Now()),
			))

		res, total, _, err := i.Search(t.Context(), loc, nil, "", true, 0, 2000)
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, res[testCategory], 1)
		assert.Equal(t, key, res[testCategory][0].Key)
		assert.Equal(t, "default_val", res[testCategory][0].Value)
	})

	t.Run("populates last edited", func(t *testing.T) {
		updated := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
		i, mocks := getInstance(t)
		mocks.read.ExpectQuery("-- name: SelectSettings").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{
				"key", "value", "type", "updated_at",
			}).AddRow(
				"test."+string(key), db.FromString("modified_val"), repository.SettingTypeString,
				db.FromTime(updated),
			))

		res, _, _, err := i.Search(t.Context(), loc, nil, "", true, 0, 2000)
		require.NoError(t, err)
		require.Len(t, res[testCategory], 1)
		require.NotNil(t, res[testCategory][0].LastEdited)
		assert.Equal(t, updated, *res[testCategory][0].LastEdited)
	})

	t.Run("last edited is nil when updated is null", func(t *testing.T) {
		i, mocks := getInstance(t)
		mocks.read.ExpectQuery("-- name: SelectSettings").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{
				"key", "value", "type", "updated_at",
			}).AddRow(
				"test."+string(key), db.FromString("modified_val"), repository.SettingTypeString,
				pgtype.Timestamptz{},
			))

		res, _, _, err := i.Search(t.Context(), loc, nil, string(key), false, 0, 2000)
		require.NoError(t, err)
		require.Len(t, res[testCategory], 1)
		assert.Nil(t, res[testCategory][0].LastEdited)
	})

	t.Run("only modified includes legacy rows with null updated_at", func(t *testing.T) {
		i, mocks := getInstance(t)
		mocks.read.ExpectQuery("-- name: SelectSettings").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{
				"key", "value", "type", "updated_at",
			}).AddRow(
				"test."+string(key), db.FromString("modified_val"), repository.SettingTypeString,
				pgtype.Timestamptz{},
			))

		res, _, _, err := i.Search(t.Context(), loc, nil, string(key), true, 0, 2000)
		require.NoError(t, err)
		require.Len(t, res[testCategory], 1)
		assert.Nil(t, res[testCategory][0].LastEdited)
	})

	t.Run("no db row means nil last edited", func(t *testing.T) {
		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		keyStr := string(key)
		partial := keyStr[24:]

		res, _, _, err := i.Search(t.Context(), loc, nil, partial, false, 0, 2000)
		require.NoError(t, err)
		require.Len(t, res[testCategory], 1)
		assert.Nil(t, res[testCategory][0].LastEdited)
	})

	t.Run("sensitive setting still populates last edited", func(t *testing.T) {
		sensitiveKey := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
		require.NoError(t, settings.Register(settings.RegisterParams{
			Key:       sensitiveKey,
			Category:  testCategory,
			Title:     "a title",
			Default:   "",
			Sensitive: true,
		}))

		updated := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
		i, mocks := getInstance(t)
		mocks.read.ExpectQuery("-- name: SelectSettings").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{
				"key", "value", "type", "updated_at",
			}).AddRow(
				"test."+string(sensitiveKey), db.FromString("secret"), repository.SettingTypeString,
				db.FromTime(updated),
			))

		res, _, _, err := i.Search(t.Context(), loc, nil, string(sensitiveKey), false, 0, 2000)
		require.NoError(t, err)
		require.Len(t, res[testCategory], 1)
		assert.Empty(t, res[testCategory][0].Value)
		require.NotNil(t, res[testCategory][0].LastEdited)
		assert.Equal(t, updated, *res[testCategory][0].LastEdited)
	})

	t.Run("only modified with no DB entries returns empty", func(t *testing.T) {
		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		res, total, _, err := i.Search(t.Context(), loc, nil, "", true, 0, 2000)
		require.NoError(t, err)
		assert.Equal(t, int64(0), total)
		assert.Nil(t, res)
	})

	t.Run("filter by category", func(t *testing.T) {
		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		res, total, _, err := i.Search(t.Context(), loc, []settings.Key{testCategory}, "", false, 0, 2000)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, total, int64(1))
		for catKey := range res {
			assert.Equal(t, testCategory, catKey)
		}
	})

	t.Run("filter by non-existent category returns empty", func(t *testing.T) {
		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		res, total, _, err := i.Search(t.Context(), loc, []settings.Key{"nonexistent"}, "", false, 0, 2000)
		require.NoError(t, err)
		assert.Equal(t, int64(0), total)
		assert.Nil(t, res)
	})

	t.Run("text matches title", func(t *testing.T) {
		titleKey := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
		require.NoError(t, settings.Register(settings.RegisterParams{
			Key:         titleKey,
			Category:    testCategory,
			Title:       "Unique Searchable Title",
			Default:     "val",
			Description: "some desc",
		}))

		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		res, total, _, err := i.Search(t.Context(), loc, nil, "unique searchable", false, 0, 2000)
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, res[testCategory], 1)
		assert.Equal(t, titleKey, res[testCategory][0].Key)
	})

	t.Run("text matches description", func(t *testing.T) {
		descKey := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
		require.NoError(t, settings.Register(settings.RegisterParams{
			Key:         descKey,
			Category:    testCategory,
			Title:       "another title here",
			Default:     "val",
			Description: "Very Specific Description Text",
		}))

		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		res, total, _, err := i.Search(t.Context(), loc, nil, "very specific description", false, 0, 2000)
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, res[testCategory], 1)
		assert.Equal(t, descKey, res[testCategory][0].Key)
	})

	t.Run("text search is case insensitive", func(t *testing.T) {
		caseKey := settings.Key(strings.ReplaceAll(types.NewIDV7Random().String(), "-", ""))
		require.NoError(t, settings.Register(settings.RegisterParams{
			Key:      caseKey,
			Category: testCategory,
			Title:    "CaSe InSeNsItIvE Title",
			Default:  "val",
		}))

		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		res, total, _, err := i.Search(t.Context(), loc, nil, "CASE INSENSITIVE", false, 0, 2000)
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, res[testCategory], 1)
		assert.Equal(t, caseKey, res[testCategory][0].Key)
	})

	t.Run("combined category and text filter", func(t *testing.T) {
		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		keyStr := string(key)
		partial := keyStr[24:]

		res, total, _, err := i.Search(t.Context(), loc, []settings.Key{testCategory}, partial, false, 0, 2000)
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, res[testCategory], 1)
		assert.Equal(t, key, res[testCategory][0].Key)
	})

	t.Run("count by category reflects totals before pagination", func(t *testing.T) {
		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		_, total, countByCategory, err := i.Search(t.Context(), loc, nil, "", false, 0, 1)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, total, int64(2))
		assert.Contains(t, countByCategory, testCategory)
		assert.GreaterOrEqual(t, countByCategory[testCategory], int64(2))

		// Sum of all category counts must equal total.
		var sum int64
		for _, c := range countByCategory {
			sum += c
		}
		assert.Equal(t, total, sum)
	})

	t.Run("count by category empty when no results", func(t *testing.T) {
		i, mocks := getInstance(t)
		mockGetSettingsEmpty(t, mocks)

		_, total, countByCategory, err := i.Search(t.Context(), loc, nil, "zzzzzz_nonexistent_zzzzz", false, 0, 2000)
		require.NoError(t, err)
		assert.Equal(t, int64(0), total)
		assert.Empty(t, countByCategory)
	})
}
