package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Distribution checks run many iterations to keep flakes negligible.

func Test_pickProjectMemberCounts_AtLeastOneMember(t *testing.T) {
	for ws := 1; ws <= 50; ws++ {
		for range 50 {
			m, _ := pickProjectMemberCounts(ws)
			assert.GreaterOrEqual(t, m, 1)
			assert.LessOrEqual(t, m, ws)
		}
	}
}

func Test_pickProjectMemberCounts_AtLeastOneAdmin(t *testing.T) {
	for ws := 1; ws <= 50; ws++ {
		for range 50 {
			m, a := pickProjectMemberCounts(ws)
			assert.GreaterOrEqual(t, a, 1)
			assert.LessOrEqual(t, a, m)
		}
	}
}

func Test_pickProjectMemberCounts_MemberRange(t *testing.T) {
	// 100 workspace members → 10..80 members per project. ceil rounds up
	// so the lower bound is 10 (10% of 100) and the upper bound is 80
	// (80% of 100). Verify across many samples.
	const wsMembers = 100
	minSeen, maxSeen := wsMembers, 0
	for range 5000 {
		m, _ := pickProjectMemberCounts(wsMembers)
		if m < minSeen {
			minSeen = m
		}
		if m > maxSeen {
			maxSeen = m
		}
	}
	assert.GreaterOrEqual(t, minSeen, 10)
	assert.LessOrEqual(t, maxSeen, 80)
}

func Test_pickProjectMemberCounts_LargeWorkspaceProducesMultipleAdmins(t *testing.T) {
	// Picking ~50% of 100 members typically means ~5 admins per project.
	// At least one run in 1000 should produce more than the 1-member
	// floor — proving the percent path runs, not just the floor.
	multiAdmin := 0
	for range 1000 {
		_, a := pickProjectMemberCounts(100)
		if a > 1 {
			multiAdmin++
		}
	}
	assert.Positive(t, multiAdmin)
}

func Test_pickProjectMemberCounts_SingleMemberWorkspace(t *testing.T) {
	for range 100 {
		m, a := pickProjectMemberCounts(1)
		assert.Equal(t, 1, m)
		assert.Equal(t, 1, a)
	}
}
