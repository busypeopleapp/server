package workspacesettings_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestRegister(t *testing.T) {
	t.Run("an int needs a cap", func(t *testing.T) {
		err := workspacesettings.Register(workspacesettings.RegisterParams{
			Key: "test.nocap", Default: int64(1), Title: "No cap",
		})
		require.ErrorIs(t, err, workspacesettings.ErrInvalidRegistration)
	})
	t.Run("a fixed maximum stands for a cap, the default within it and on its step", func(t *testing.T) {
		for key, p := range map[workspacesettings.Key]workspacesettings.RegisterParams{
			"test.above": {Default: int64(20), Max: 10},
			"test.off":   {Default: int64(7), Max: 10, Step: 5},
		} {
			p.Key, p.Title = key, "Bad"
			require.ErrorIs(t, workspacesettings.Register(p), workspacesettings.ErrInvalidRegistration, key)
		}
	})
	t.Run("the default must be an int64 or a bool", func(t *testing.T) {
		err := workspacesettings.Register(workspacesettings.RegisterParams{
			Key: "test.string", Default: "x", Title: "String",
		})
		require.ErrorIs(t, err, workspacesettings.ErrInvalidRegistration)
	})
	t.Run("values are strings of a string setting, the default among them", func(t *testing.T) {
		for key, p := range map[workspacesettings.Key]workspacesettings.RegisterParams{
			"test.notstring": {Default: "a", Values: []settings.Choice{{Value: "a"}, {Value: 1}}},
			"test.nodefault": {Default: "c", Values: []settings.Choice{{Value: "a"}, {Value: "b"}}},
			"test.notkind":   {Default: true, Values: []settings.Choice{{Value: "a"}}},
		} {
			p.Key, p.Title = key, "Bad"
			require.ErrorIs(t, workspacesettings.Register(p), workspacesettings.ErrInvalidRegistration, key)
		}
	})
	t.Run("a setting needs its category registered", func(t *testing.T) {
		err := workspacesettings.Register(workspacesettings.RegisterParams{
			Key: "nowhere.flag", Default: true, Title: "Flag",
		})
		require.ErrorIs(t, err, workspacesettings.ErrInvalidRegistration)
	})
	t.Run("a category is registered once", func(t *testing.T) {
		err := workspacesettings.RegisterCategory(workspacesettings.CategoryInfo{Key: "test", Title: "Again"})
		require.ErrorIs(t, err, workspacesettings.ErrInvalidRegistration)
		assert.Equal(t, "test", workspacesettings.CategoryOf("test.limit"))
	})
	t.Run("a key is registered once", func(t *testing.T) {
		err := workspacesettings.Register(
			workspacesettings.RegisterParams{Key: flagKey, Default: false, Title: "Again"},
		)
		require.ErrorIs(t, err, workspacesettings.ErrInvalidRegistration)
	})
}

func TestInstance_Int(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("default when not stored", func(t *testing.T) {
		i, m := getInstance(t)
		expectRows(t, m, pgxmock.NewRows(settingColumns))
		expectCap(m, 50)
		v, err := i.Int(t.Context(), ws, limitKey)
		require.NoError(t, err)
		assert.Equal(t, int64(10), v)
	})

	t.Run("a stored value above a lowered cap is read as the cap", func(t *testing.T) {
		i, m := getInstance(t)
		expectRows(
			t,
			m,
			pgxmock.NewRows(settingColumns).AddRow(ws, string(limitKey), "40", time.Now(), types.NullIDV7{}),
		)
		expectCap(m, 20)
		v, err := i.Int(t.Context(), ws, limitKey)
		require.NoError(t, err)
		assert.Equal(t, int64(20), v)
	})

	t.Run("unknown key and wrong kind", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Int(t.Context(), ws, "test.unknown")
		require.ErrorIs(t, err, workspacesettings.ErrUnknownSetting)
		_, err = i.Int(t.Context(), ws, flagKey)
		require.ErrorIs(t, err, workspacesettings.ErrWrongKind)
	})
}

func TestInstance_Bool(t *testing.T) {
	ws := types.NewIDV7Random()
	i, m := getInstance(t)
	expectRows(t, m, pgxmock.NewRows(settingColumns).AddRow(ws, string(flagKey), "false", time.Now(), types.NullIDV7{}))
	v, err := i.Bool(t.Context(), ws, flagKey)
	require.NoError(t, err)
	assert.False(t, v)
}

func TestInstance_Customized(t *testing.T) {
	ws := types.NewIDV7Random()
	i, m := getInstance(t)
	for range 2 {
		expectRows(t, m, pgxmock.NewRows(settingColumns).
			AddRow(ws, string(keptKey), "true", time.Now(), types.NullIDV7{}))
	}
	set, err := i.Customized(t.Context(), ws, keptKey)
	require.NoError(t, err)
	assert.True(t, set, "set to its default on purpose")
	set, err = i.Customized(t.Context(), ws, flagKey)
	require.NoError(t, err)
	assert.False(t, set)
	_, err = i.Customized(t.Context(), ws, "test.unknown")
	require.ErrorIs(t, err, workspacesettings.ErrUnknownSetting)
}

func TestInstance_Preview_KeepDefault(t *testing.T) {
	i, _ := getInstance(t)
	got, err := i.Preview(t.Context(), types.NewIDV7Random(), []workspacesettings.Change{
		{Key: keptKey, Value: new("true")}, {Key: keptKey}, {Key: flagKey, Value: new("true")},
	})
	require.NoError(t, err)
	assert.Equal(t, []workspacesettings.Change{
		{Key: keptKey, Value: new("true")}, {Key: keptKey}, {Key: flagKey},
	}, got, "only a null value resets a setting that keeps its default")
}

func TestInstance_InstanceCap(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a setting the instance turned off reads as off, keeping its value", func(t *testing.T) {
		i, m := getInstance(t)
		expectPlan(m, nil)
		m.flagCapOff = true
		expectRows(t, m, pgxmock.NewRows(settingColumns))
		on, err := i.Bool(t.Context(), ws, cappedKey)
		require.NoError(t, err)
		assert.False(t, on)

		expectRows(t, m, pgxmock.NewRows(settingColumns))
		expectCap(m, 50)
		list, err := i.List(t.Context(), ws)
		require.NoError(t, err)
		for _, s := range list {
			if s.Key == cappedKey {
				assert.False(t, s.Available)
				assert.Equal(t, workspacesettings.UnavailableInstance, s.UnavailableReason)
				assert.Equal(t, "false", s.Value)
				assert.False(t, s.Customized)
			}
		}
	})

	t.Run("a setting the instance allows reads its value", func(t *testing.T) {
		i, m := getInstance(t)
		expectPlan(m, nil)
		expectRows(t, m, pgxmock.NewRows(settingColumns))
		on, err := i.Bool(t.Context(), ws, cappedKey)
		require.NoError(t, err)
		assert.True(t, on)
	})

	t.Run("refuses turning on a setting the instance turned off", func(t *testing.T) {
		i, m := getInstance(t)
		expectPlan(m, nil)
		m.flagCapOff = true
		_, err := i.Set(t.Context(), ws, []workspacesettings.Change{{Key: cappedKey, Value: new("true")}}, &admin)
		require.ErrorIs(t, err, workspacesettings.ErrOffOnInstance)
	})
}

func TestInstance_List(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	expectRows(t, m, pgxmock.NewRows(settingColumns).
		AddRow(ws, string(limitKey), "12", time.Now(), types.NewNullIDV7FromIDV7(&admin)))
	expectCap(m, 50)
	expectPlan(m, nil)

	list, err := i.List(t.Context(), ws)
	require.NoError(t, err)
	byKey := map[workspacesettings.Key]workspacesettings.Setting{}
	for _, s := range list {
		byKey[s.Key] = s
	}
	limit := byKey[limitKey]
	assert.Equal(t, "12", limit.Value)
	assert.Equal(t, "10", limit.Default)
	assert.True(t, limit.Customized)
	assert.Equal(t, int64(1), *limit.Min)
	assert.Equal(t, int64(50), *limit.Max)
	assert.Equal(t, admin, *limit.UpdatedBy)

	stepped := byKey[steppedKey]
	assert.Equal(t, "30", stepped.Value)
	assert.Equal(t, int64(1440), *stepped.Max)
	assert.Equal(t, int64(5), *stepped.Step)
	assert.Nil(t, limit.Step)

	flag := byKey[flagKey]
	assert.Equal(t, "true", flag.Value)
	assert.False(t, flag.Customized)
	assert.Nil(t, flag.Max)
	assert.Nil(t, flag.Values)

	assert.Equal(t, []settings.Option{
		{Value: "en_US", Label: "English (United States)"},
		{Value: "fr_FR", Label: "Français (France)"},
	}, byKey[workspacesettings.DefaultLocale].Values)
}

func TestInstance_Set(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("stores a value, resets one equal to its default and logs each change", func(t *testing.T) {
		i, m := getInstance(t)
		expectCap(m, 50)
		expectPlan(m, nil)

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: UpsertWorkspaceSetting").
			WithArgs(ws, string(limitKey), "25", types.NewNullIDV7FromIDV7(&admin)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: DeleteWorkspaceSetting").
			WithArgs(ws, string(flagKey)).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectCommit()
		m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.SubjectType == repository.AdminLogSubjectTypeWorkspace && p.SubjectID == ws.String() &&
				p.Metadata["setting"] == string(limitKey) && p.Metadata["value"] == "25"
		}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
		m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.Metadata["setting"] == string(flagKey) && p.Metadata["value"] == ""
		}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
		m.store.On("Delete", mock.Anything, "workspace_settings:"+ws.String()).Once()
		expectRows(t, m, pgxmock.NewRows(settingColumns).
			AddRow(ws, string(limitKey), "25", time.Now(), types.NewNullIDV7FromIDV7(&admin)))

		limitChanged := testhelpers.WatchMetric(t, "bp_workspacesettings_changes_total", "key", string(limitKey))
		flagChanged := testhelpers.WatchMetric(t, "bp_workspacesettings_changes_total", "key", string(flagKey))
		list, err := i.Set(t.Context(), ws, []workspacesettings.Change{
			{Key: limitKey, Value: new("25")},
			{Key: flagKey, Value: new("true")},
		}, &admin)
		require.NoError(t, err)
		// Every setting registered, the seven test ones among them (the
		// packages the test binary loads register theirs too).
		tests := 0
		for _, st := range list {
			if strings.HasPrefix(string(st.Key), "test.") {
				tests++
			}
		}
		assert.Equal(t, 7, tests)
		limitChanged(1)
		flagChanged(1)
	})

	t.Run("refuses values out of bounds or unparseable, without writing", func(t *testing.T) {
		i, m := getInstance(t)
		expectCap(m, 50)
		expectPlan(m, nil)
		for _, v := range []string{"0", "51", "abc"} {
			_, err := i.Set(t.Context(), ws, []workspacesettings.Change{{Key: limitKey, Value: new(v)}}, &admin)
			require.ErrorIs(t, err, workspacesettings.ErrInvalidValue, v)
		}
		for _, v := range []string{"0", "7", "1445"} {
			_, err := i.Set(t.Context(), ws, []workspacesettings.Change{{Key: steppedKey, Value: new(v)}}, &admin)
			require.ErrorIs(t, err, workspacesettings.ErrInvalidValue, v)
		}
		_, err := i.Set(t.Context(), ws, []workspacesettings.Change{{Key: flagKey, Value: new("maybe")}}, &admin)
		require.ErrorIs(t, err, workspacesettings.ErrInvalidValue)
		_, err = i.Set(t.Context(), ws, []workspacesettings.Change{{Key: "test.unknown"}}, &admin)
		require.ErrorIs(t, err, workspacesettings.ErrUnknownSetting)
		_, err = i.Set(t.Context(), ws, []workspacesettings.Change{
			{Key: workspacesettings.DefaultLocale, Value: new("xx_XX")},
		}, &admin)
		require.ErrorIs(t, err, workspacesettings.ErrInvalidValue)
	})
}

func TestInstance_Plan(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()
	stored := func() *pgxmock.Rows {
		return pgxmock.NewRows(settingColumns).
			AddRow(ws, string(gatedKey), "true", time.Now(), types.NullIDV7{}).
			AddRow(ws, string(plannedKey), "40", time.Now(), types.NullIDV7{})
	}

	t.Run("without a plan, everything is available", func(t *testing.T) {
		i, m := getInstance(t)
		expectPlan(m, nil)
		expectRows(t, m, stored())
		on, err := i.Bool(t.Context(), ws, gatedKey)
		require.NoError(t, err)
		assert.True(t, on)
	})

	t.Run("a feature left out of the plan turns its setting off, keeping the stored value", func(t *testing.T) {
		i, m := getInstance(t)
		expectPlan(m, testPlan(nil, nil))
		expectRows(t, m, stored())
		on, err := i.Bool(t.Context(), ws, gatedKey)
		require.NoError(t, err)
		assert.False(t, on)

		expectRows(t, m, stored())
		expectCap(m, 50)
		list, err := i.List(t.Context(), ws)
		require.NoError(t, err)
		for _, s := range list {
			if s.Key == gatedKey {
				assert.False(t, s.Available)
				assert.Equal(t, planFeature, s.Feature)
				assert.Equal(t, "false", s.Value, "read as off")
				assert.True(t, s.Customized, "the stored value is kept")
			}
		}
	})

	t.Run("a feature included by the plan reads the stored value", func(t *testing.T) {
		i, m := getInstance(t)
		expectPlan(m, testPlan([]plans.Feature{planFeature}, nil))
		expectRows(t, m, stored())
		on, err := i.Bool(t.Context(), ws, gatedKey)
		require.NoError(t, err)
		assert.True(t, on)
	})

	t.Run("a plan limit lowers the cap of an int setting", func(t *testing.T) {
		i, m := getInstance(t)
		expectPlan(m, testPlan(nil, map[plans.LimitKey]int64{planLimit: 20}))
		expectRows(t, m, stored())
		expectCap(m, 50)
		v, err := i.Int(t.Context(), ws, plannedKey)
		require.NoError(t, err)
		assert.Equal(t, int64(20), v)
	})

	t.Run("an instance cap below the plan limit still applies", func(t *testing.T) {
		i, m := getInstance(t)
		expectPlan(m, testPlan(nil, map[plans.LimitKey]int64{planLimit: 45}))
		expectRows(t, m, stored())
		expectCap(m, 30)
		v, err := i.Int(t.Context(), ws, plannedKey)
		require.NoError(t, err)
		assert.Equal(t, int64(30), v)
	})

	t.Run("refuses turning on a feature or going above a limit the plan leaves out", func(t *testing.T) {
		i, m := getInstance(t)
		expectPlan(m, testPlan(nil, map[plans.LimitKey]int64{planLimit: 20}))
		expectCap(m, 50)
		_, err := i.Set(t.Context(), ws, []workspacesettings.Change{{Key: gatedKey, Value: new("true")}}, &admin)
		require.ErrorIs(t, err, workspacesettings.ErrNotInPlan)
		_, err = i.Set(t.Context(), ws, []workspacesettings.Change{{Key: plannedKey, Value: new("21")}}, &admin)
		require.ErrorIs(t, err, workspacesettings.ErrNotInPlan)
	})

	t.Run("plan errors are returned", func(t *testing.T) {
		i, m := getInstance(t)
		m.plans.On("Entitlements", mock.Anything, ws).Return(plans.Entitlements{}, assert.AnError).Once()
		expectRows(t, m, stored())
		_, err := i.Bool(t.Context(), ws, gatedKey)
		require.ErrorIs(t, err, assert.AnError)
	})
}

func TestInstance_SetTx(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()
	french := []workspacesettings.Change{{Key: workspacesettings.DefaultLocale, Value: new("fr_FR")}}

	t.Run("writes in the caller's transaction, reading neither the plan nor the settings", func(t *testing.T) {
		// No call to the plans nor the store is expected: either would cache
		// what a workspace not committed yet has.
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: UpsertWorkspaceSetting").
			WithArgs(ws, string(workspacesettings.DefaultLocale), "fr_FR", types.NewNullIDV7FromIDV7(&admin)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectRollback()
		m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.SubjectID == ws.String() && *p.Admin == admin &&
				p.Metadata["setting"] == string(workspacesettings.DefaultLocale) && p.Metadata["value"] == "fr_FR"
		}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()

		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		require.NoError(t, i.SetTx(t.Context(), tx, ws, french, &admin))
		require.NoError(t, tx.Rollback(t.Context()), "still the caller's to end")
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("refuses an invalid value without writing", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		err = i.SetTx(t.Context(), tx, ws, []workspacesettings.Change{
			{Key: workspacesettings.DefaultLocale, Value: new("xx_XX")},
		}, &admin)
		require.ErrorIs(t, err, workspacesettings.ErrInvalidValue)
	})

	t.Run("a failed write is reported", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: UpsertWorkspaceSetting").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(assert.AnError)
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		require.Error(t, i.SetTx(t.Context(), tx, ws, french, &admin))
	})
}

func TestInstance_SetIfUnset(t *testing.T) {
	ws := types.NewIDV7Random()
	set := func(t *testing.T, i *workspacesettings.Instance, m *mocks, value string) (string, error) {
		t.Helper()
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		return i.SetIfUnset(t.Context(), tx, ws, keptKey, value)
	}
	for name, inserted := range map[string]bool{"never set": true, "set already: kept, and not logged": false} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			stored := "false"
			if inserted {
				stored = "true"
				m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
					return p.SubjectID == ws.String() && p.Admin == nil &&
						p.Metadata["setting"] == string(keptKey) && p.Metadata["value"] == "true"
				}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
			}
			m.write.MatchExpectationsInOrder(false)
			m.write.ExpectQuery("-- name: InsertWorkspaceSetting").WithArgs(ws, string(keptKey), "true").
				WillReturnRows(pgxmock.NewRows([]string{"value", "inserted"}).AddRow(stored, inserted))
			got, err := set(t, i, m, "true")
			require.NoError(t, err)
			assert.Equal(t, stored, got)
			require.NoError(t, m.write.ExpectationsWereMet())
		})
	}

	t.Run("an invalid value", func(t *testing.T) {
		i, m := getInstance(t)
		_, err := set(t, i, m, "maybe")
		require.ErrorIs(t, err, workspacesettings.ErrInvalidValue)
	})
}

func TestInstance_Forget(t *testing.T) {
	i, m := getInstance(t)
	ws := types.NewIDV7Random()
	m.store.On("Delete", mock.Anything, "workspace_settings:"+ws.String()).Once()
	i.Forget(t.Context(), ws)
}
