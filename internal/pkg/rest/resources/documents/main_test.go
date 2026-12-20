package documents_test

import (
	"testing"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/testhelpers"
	docsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/documents"
)

type mocks struct {
	documents *docsMocks.Documents
	projects  *docsMocks.Projects
	members   *docsMocks.Members
	groups    *docsMocks.Groups
	chats     *docsMocks.Chats
	calendars *docsMocks.Calendars
	files     *docsMocks.Files
	emoji     *docsMocks.CustomEmoji
	pdf       *docsMocks.PDF
	renders   *docsMocks.Renders
	guests    *docsMocks.Guests
}

func getInstance(t testing.TB) (*documents.Resources, *mocks) {
	t.Helper()
	m := &mocks{
		documents: docsMocks.NewDocuments(t),
		projects:  docsMocks.NewProjects(t),
		members:   docsMocks.NewMembers(t),
		groups:    docsMocks.NewGroups(t),
		chats:     docsMocks.NewChats(t),
		calendars: docsMocks.NewCalendars(t),
		files:     docsMocks.NewFiles(t),
		emoji:     docsMocks.NewCustomEmoji(t),
		pdf:       docsMocks.NewPDF(t),
		renders:   docsMocks.NewRenders(t),
		guests:    docsMocks.NewGuests(t),
	}
	return documents.New(m.documents, m.projects, m.members, m.groups, m.chats, m.calendars, m.files, m.emoji, m.pdf,
		m.renders, testhelpers.GetTestApps(t), m.guests, zap.NewNop()), m
}
