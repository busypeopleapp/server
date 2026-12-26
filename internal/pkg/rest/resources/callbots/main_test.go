package callbots_test

import (
	"testing"

	"busypeople.tech/server/internal/pkg/rest/resources/callbots"
	callbotsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/callbots"
)

func getInstance(t testing.TB) (*callbots.Resources, *callbotsMocks.Chats) {
	t.Helper()
	m := callbotsMocks.NewChats(t)
	return callbots.New(m), m
}
