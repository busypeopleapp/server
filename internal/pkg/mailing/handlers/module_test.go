package handlers_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
)

func Test_Module_RegistersHandlersOnStart(t *testing.T) {
	m := getInstance(t)

	m.broker.On(
		"RegisterHandler",
		"send mail on project member added",
		broker.ChannelNormal,
		messages.TypeProjectAddedMember,
		mock.Anything,
	).Return(nil).Once()
	m.broker.On(
		"RegisterHandler",
		"send mail on project admin granted",
		broker.ChannelNormal,
		messages.TypeProjectGrantAdmin,
		mock.Anything,
	).Return(nil).Once()
	m.broker.On(
		"RegisterHandler",
		"send mail on project member removed",
		broker.ChannelNormal,
		messages.TypeProjectRemovedMember,
		mock.Anything,
	).Return(nil).Once()
	m.broker.On(
		"RegisterHandler",
		"send mail on project admin revoked",
		broker.ChannelNormal,
		messages.TypeProjectRevokeAdmin,
		mock.Anything,
	).Return(nil).Once()
	m.broker.On(
		"RegisterHandler",
		"send mail on workspace member added",
		broker.ChannelNormal,
		messages.TypeWorkspaceAddedMember,
		mock.Anything,
	).Return(nil).Once()
	m.broker.On(
		"RegisterHandler",
		"send mail on workspace admin granted",
		broker.ChannelNormal,
		messages.TypeWorkspaceGrantAdmin,
		mock.Anything,
	).Return(nil).Once()
	m.broker.On(
		"RegisterHandler",
		"send mail on workspace member removed",
		broker.ChannelNormal,
		messages.TypeWorkspaceRemovedMember,
		mock.Anything,
	).Return(nil).Once()
	m.broker.On(
		"RegisterHandler",
		"send mail on workspace admin revoked",
		broker.ChannelNormal,
		messages.TypeWorkspaceRevokeAdmin,
		mock.Anything,
	).Return(nil).Once()
	m.broker.On(
		"RegisterHandler",
		"send mail on workspace settings cut by the plan",
		broker.ChannelNormal,
		messages.TypeWorkspaceSettingsCut,
		mock.Anything,
	).Return(nil).Once()

	require.NoError(t, m.lc.Start(t.Context()))
}

func Test_Module_StartReturnsErrorWhenRegistrationFails(t *testing.T) {
	m := getInstance(t)

	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("boom")).Once()

	err := m.lc.Start(t.Context())
	require.Error(t, err)
	require.ErrorContains(t, err, "boom")
}

func Test_Module_UnregistersHandlersOnStop(t *testing.T) {
	m := getInstance(t)

	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Times(9)
	m.broker.On(
		"UnregisterHandler",
		"send mail on project member added",
		broker.ChannelNormal,
		messages.TypeProjectAddedMember,
	).Return().Once()
	m.broker.On(
		"UnregisterHandler",
		"send mail on project admin granted",
		broker.ChannelNormal,
		messages.TypeProjectGrantAdmin,
	).Return().Once()
	m.broker.On(
		"UnregisterHandler",
		"send mail on project member removed",
		broker.ChannelNormal,
		messages.TypeProjectRemovedMember,
	).Return().Once()
	m.broker.On(
		"UnregisterHandler",
		"send mail on project admin revoked",
		broker.ChannelNormal,
		messages.TypeProjectRevokeAdmin,
	).Return().Once()
	m.broker.On(
		"UnregisterHandler",
		"send mail on workspace member added",
		broker.ChannelNormal,
		messages.TypeWorkspaceAddedMember,
	).Return().Once()
	m.broker.On(
		"UnregisterHandler",
		"send mail on workspace admin granted",
		broker.ChannelNormal,
		messages.TypeWorkspaceGrantAdmin,
	).Return().Once()
	m.broker.On(
		"UnregisterHandler",
		"send mail on workspace member removed",
		broker.ChannelNormal,
		messages.TypeWorkspaceRemovedMember,
	).Return().Once()
	m.broker.On(
		"UnregisterHandler",
		"send mail on workspace admin revoked",
		broker.ChannelNormal,
		messages.TypeWorkspaceRevokeAdmin,
	).Return().Once()
	m.broker.On(
		"UnregisterHandler",
		"send mail on workspace settings cut by the plan",
		broker.ChannelNormal,
		messages.TypeWorkspaceSettingsCut,
	).Return().Once()

	require.NoError(t, m.lc.Start(t.Context()))
	require.NoError(t, m.lc.Stop(t.Context()))
}
