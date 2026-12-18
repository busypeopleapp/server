package slugs_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/pkg/slugs"
)

func TestValid(t *testing.T) {
	for _, ok := range []string{"a", "a1", "team-board", "2026-sprint-12", strings.Repeat("a", slugs.MaxLength)} {
		assert.True(t, slugs.Valid(ok), ok)
	}
	for _, bad := range []string{
		"", "Team", "team board", "team--board", "-team", "team-", "team_board", "été",
		strings.Repeat("a", slugs.MaxLength+1),
	} {
		assert.False(t, slugs.Valid(bad), bad)
	}
}

func TestBase(t *testing.T) {
	assert.Equal(t, "ete-2026-sprint", slugs.Base("Été 2026 / Sprint", "x"))
	assert.Equal(t, "team-board", slugs.Base("  Team   Board!! ", "x"))
	assert.Equal(t, "fallback", slugs.Base("🚀🚀", "fallback"))
	assert.Equal(t, "fallback", slugs.Base("", "fallback"))

	long := slugs.Base(strings.Repeat("a", 300), "x")
	assert.Len(t, long, slugs.MaxLength-8)
	assert.True(t, slugs.Valid(long+"-99999"))

	// Truncation never leaves a trailing hyphen.
	cut := slugs.Base(strings.Repeat("a", slugs.MaxLength-9)+" bcd", "x")
	assert.True(t, slugs.Valid(cut), cut)
}

func TestFirstFree(t *testing.T) {
	assert.Equal(t, "sprint", slugs.FirstFree("sprint", nil))
	assert.Equal(t, "sprint", slugs.FirstFree("sprint", []string{"sprint-2"}))
	assert.Equal(t, "sprint-2", slugs.FirstFree("sprint", []string{"sprint"}))
	assert.Equal(t, "sprint-3", slugs.FirstFree("sprint", []string{"sprint", "sprint-2", "sprint-4"}))
}
