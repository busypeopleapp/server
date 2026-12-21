package settings_test

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/rest/resources/settings"
	settingsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/settings"
)

type mocks struct {
	settings *settingsMocks.Settings
	realtime *settingsMocks.Feature
	mailing  *settingsMocks.Service
	pdf      *settingsMocks.Service
	mfa      *settingsMocks.MFA
	apps     *settingsMocks.AppVersions
}

func getInstance(t testing.TB) (*settings.Resources, *mocks) {
	t.Helper()

	m := mocks{
		settings: settingsMocks.NewSettings(t),
		realtime: settingsMocks.NewFeature(t),
		mailing:  settingsMocks.NewService(t),
		pdf:      settingsMocks.NewService(t),
		mfa:      settingsMocks.NewMFA(t),
		apps:     settingsMocks.NewAppVersions(t),
	}

	m.realtime.On("Enabled").Return(true).Maybe()
	m.mailing.On("Enabled", mock.Anything).Return(true).Maybe()
	m.pdf.On("Enabled", mock.Anything).Return(true).Maybe()
	m.apps.On("MinVersions", mock.Anything).Return(map[auth.ClientKind]string{}).Maybe()

	t.Cleanup(func() {
		m.settings.AssertExpectations(t)
	})

	instance := settings.New(m.settings, m.realtime, m.mailing, m.pdf, m.mfa, m.apps, zap.NewNop())

	return instance, &m
}
