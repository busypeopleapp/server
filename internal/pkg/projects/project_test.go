package projects_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/testhelpers"
)

func Test_Project_Getters(t *testing.T) {
	p, _ := getProject(t)
	pDB := testhelpers.GetTestDBProject(t)

	assert.Equal(t, pDB.ID, p.ID())
	assert.Equal(t, "Test Project", p.Name())
	assert.Equal(t, pDB.Workspace, p.Workspace())
	assert.False(t, p.CreatedAt().IsZero())
	assert.False(t, p.UpdatedAt().IsZero())
}
