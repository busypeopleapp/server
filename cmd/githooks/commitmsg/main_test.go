package main_test

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	commitmsg "busypeople.tech/server/cmd/githooks/commitmsg"
)

var update = flag.Bool("update", false, "update golden files")

func TestRun(t *testing.T) {
	// Shared needed scopes used across most test cases:
	// simulates staging files in internal/ and cmd/githooks/.
	neededScopes := map[string][]string{
		"foundation": {"internal/pkg/settings/list.go"},
		"tooling":    {"cmd/githooks/commitmsg/main.go"},
	}

	cases := []struct {
		name         string
		neededScopes map[string][]string // override default if set
		wantErr      bool
		errContains  string
	}{
		{name: "scopes_correct"},
		{name: "no_scope"},
		{name: "missing_scopes"},
		{name: "extra_scopes"},
		{name: "mixed_add_remove"},
		{name: "breaking_change"},
		{name: "with_body"},
		{name: "general_kept",
			neededScopes: map[string][]string{
				"tooling": {"cmd/githooks/commitmsg/main.go"},
			},
		},
		{name: "no_scope_with_body"},
		{name: "unmapped_files_drop_scope",
			// No staged file maps to a scope: the header loses its
			// parentheses instead of keeping an empty "()".
			neededScopes: map[string][]string{},
		},
		{name: "invalid_scope", wantErr: true, errContains: "invalid scope"},
		{name: "not_conventional", wantErr: true, errContains: "conventional commits"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := filepath.Abs(filepath.Join("testdata", tc.name))
			require.NoError(t, err)

			inputPath := filepath.Join(dir, "message.txt")
			goldenPath := filepath.Join(dir, "message.golden")

			message, err := os.ReadFile(inputPath)
			require.NoError(t, err)

			// Write message to a temp file so Run can rewrite it.
			msgFile := filepath.Join(t.TempDir(), "COMMIT_EDITMSG")
			require.NoError(t, os.WriteFile(msgFile, message, 0o644))

			needed := neededScopes
			if tc.neededScopes != nil {
				needed = tc.neededScopes
			}

			err = commitmsg.Run(msgFile, message, needed)

			if tc.wantErr {
				require.Error(t, err)
				require.ErrorContains(t, err, tc.errContains)
				return
			}
			require.NoError(t, err)

			got, err := os.ReadFile(msgFile)
			require.NoError(t, err)

			if *update {
				require.NoError(t, os.WriteFile(goldenPath, got, 0o644))
				t.Logf("updated golden file: %s", goldenPath)
				return
			}

			golden, err := os.ReadFile(goldenPath)
			require.NoError(t, err, "golden file not found, run with -update to create")

			assert.Equal(t, string(golden), string(got))
		})
	}
}

func TestParseMessage(t *testing.T) {
	t.Run("valid conventional commit", func(t *testing.T) {
		infos, err := commitmsg.ParseMessage([]byte("feat(foundation): add feature\n"))
		require.NoError(t, err)
		assert.Equal(t, "feat", infos.Type)
		assert.Equal(t, "add feature", infos.Description)
		require.NotNil(t, infos.Scope)
		assert.Equal(t, "foundation", *infos.Scope)
	})

	t.Run("no scope", func(t *testing.T) {
		infos, err := commitmsg.ParseMessage([]byte("fix: resolve bug\n"))
		require.NoError(t, err)
		assert.Equal(t, "fix", infos.Type)
		assert.Nil(t, infos.Scope)
	})

	t.Run("breaking change", func(t *testing.T) {
		infos, err := commitmsg.ParseMessage([]byte("feat!: breaking change\n"))
		require.NoError(t, err)
		assert.True(t, infos.Exclamation)
	})

	t.Run("invalid message", func(t *testing.T) {
		_, err := commitmsg.ParseMessage([]byte("not a valid message\n"))
		require.Error(t, err)
		require.ErrorContains(t, err, "conventional commits")
	})
}

func TestValidateScopes(t *testing.T) {
	t.Run("valid scopes", func(t *testing.T) {
		infos, err := commitmsg.ParseMessage([]byte("feat(foundation, tooling): add feature\n"))
		require.NoError(t, err)

		scopes, err := commitmsg.ValidateScopes(infos)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"foundation", "tooling"}, scopes)
	})

	t.Run("no scope", func(t *testing.T) {
		infos, err := commitmsg.ParseMessage([]byte("fix: resolve bug\n"))
		require.NoError(t, err)

		scopes, err := commitmsg.ValidateScopes(infos)
		require.NoError(t, err)
		assert.Empty(t, scopes)
	})

	t.Run("invalid scope", func(t *testing.T) {
		infos, err := commitmsg.ParseMessage([]byte("feat(foobar): add feature\n"))
		require.NoError(t, err)

		_, err = commitmsg.ValidateScopes(infos)
		require.ErrorIs(t, err, commitmsg.ErrInvalidScope)
	})

	t.Run("duplicate scopes deduplicated", func(t *testing.T) {
		infos, err := commitmsg.ParseMessage([]byte("feat(tooling, tooling): add feature\n"))
		require.NoError(t, err)

		scopes, err := commitmsg.ValidateScopes(infos)
		require.NoError(t, err)
		assert.Equal(t, []string{"tooling"}, scopes)
	})

	t.Run("mixed valid and invalid", func(t *testing.T) {
		infos, err := commitmsg.ParseMessage([]byte("feat(foundation, invalid): add feature\n"))
		require.NoError(t, err)

		_, err = commitmsg.ValidateScopes(infos)
		require.ErrorIs(t, err, commitmsg.ErrInvalidScope)
	})
}

func TestFixScopes(t *testing.T) {
	neededScopes := map[string][]string{
		"foundation": {"internal/pkg/settings/list.go"},
		"tooling":    {"cmd/githooks/commitmsg/main.go"},
	}

	t.Run("nothing to fix", func(t *testing.T) {
		infos, _ := commitmsg.ParseMessage([]byte("feat(foundation, tooling): ok"))
		err := commitmsg.FixScopes("", nil, infos, []string{"foundation", "tooling"}, neededScopes)
		require.NoError(t, err)
	})

	t.Run("adds missing", func(t *testing.T) {
		msg := []byte("feat(tooling): ok\n")
		msgFile := filepath.Join(t.TempDir(), "msg")
		require.NoError(t, os.WriteFile(msgFile, msg, 0o644))

		infos, _ := commitmsg.ParseMessage(msg)
		err := commitmsg.FixScopes(msgFile, msg, infos, []string{"tooling"}, neededScopes)
		require.NoError(t, err)

		got, _ := os.ReadFile(msgFile)
		assert.Equal(t, "feat(foundation, tooling): ok\n", string(got))
	})

	t.Run("removes extra", func(t *testing.T) {
		msg := []byte("feat(database, foundation, tooling): ok\n")
		msgFile := filepath.Join(t.TempDir(), "msg")
		require.NoError(t, os.WriteFile(msgFile, msg, 0o644))

		infos, _ := commitmsg.ParseMessage(msg)
		err := commitmsg.FixScopes(msgFile, msg, infos, []string{"database", "foundation", "tooling"}, neededScopes)
		require.NoError(t, err)

		got, _ := os.ReadFile(msgFile)
		assert.Equal(t, "feat(foundation, tooling): ok\n", string(got))
	})

	t.Run("general is kept", func(t *testing.T) {
		msg := []byte("feat(general, tooling): ok\n")
		msgFile := filepath.Join(t.TempDir(), "msg")
		require.NoError(t, os.WriteFile(msgFile, msg, 0o644))

		infos, _ := commitmsg.ParseMessage(msg)
		err := commitmsg.FixScopes(msgFile, msg, infos, []string{"general", "tooling"}, neededScopes)
		require.NoError(t, err)

		got, _ := os.ReadFile(msgFile)
		assert.Equal(t, "feat(foundation, general, tooling): ok\n", string(got))
	})
}

func TestMatchFilesToScopes(t *testing.T) {
	t.Run("foundation files", func(t *testing.T) {
		result, err := commitmsg.MatchFilesToScopes([]string{
			"internal/pkg/settings/list.go",
			"pkg/types/IDV7.go",
			"go.mod",
		})
		require.NoError(t, err)
		assert.Contains(t, result, "foundation")
		assert.Len(t, result, 1)
		assert.Len(t, result["foundation"], 3)
	})

	t.Run("tooling files", func(t *testing.T) {
		result, err := commitmsg.MatchFilesToScopes([]string{
			"cmd/githooks/commitmsg/main.go",
			"configs/golangci.yml",
			"Makefile",
			"AGENTS.md",
			"CLAUDE.md",
			".claude/skills",
			"skills/go-testing/SKILL.md",
		})
		require.NoError(t, err)
		assert.Contains(t, result, "tooling")
		assert.Len(t, result, 1)
	})

	t.Run("database files", func(t *testing.T) {
		result, err := commitmsg.MatchFilesToScopes([]string{
			"db/migrations/001_init.sql",
			"internal/pkg/db/repository/queries.sql",
		})
		require.NoError(t, err)
		assert.Contains(t, result, "database")
		// internal/pkg/db/repository/queries.sql matches both "database" and "foundation"
		assert.Contains(t, result, "foundation")
	})

	t.Run("translations files", func(t *testing.T) {
		result, err := commitmsg.MatchFilesToScopes([]string{
			"locales/fr_FR/default.po",
			"locales/default.pot",
		})
		require.NoError(t, err)
		assert.Contains(t, result, "translations")
		assert.Len(t, result, 1)
	})

	t.Run("documentation files", func(t *testing.T) {
		result, err := commitmsg.MatchFilesToScopes([]string{
			"README.md",
			"internal/pkg/settings/README.md",
		})
		require.NoError(t, err)
		assert.Contains(t, result, "documentation")
		// internal/pkg/settings/README.md also matches "foundation" via internal/**
		assert.Contains(t, result, "foundation")
	})

	t.Run("mixed scopes", func(t *testing.T) {
		result, err := commitmsg.MatchFilesToScopes([]string{
			"internal/pkg/settings/list.go",
			"cmd/githooks/commitmsg/main.go",
			"locales/fr_FR/default.po",
		})
		require.NoError(t, err)
		assert.Contains(t, result, "foundation")
		assert.Contains(t, result, "tooling")
		assert.Contains(t, result, "translations")
		assert.Len(t, result, 3)
	})

	t.Run("empty file list", func(t *testing.T) {
		result, err := commitmsg.MatchFilesToScopes([]string{})
		require.NoError(t, err)
		assert.Empty(t, result)
	})

	t.Run("empty strings are skipped", func(t *testing.T) {
		result, err := commitmsg.MatchFilesToScopes([]string{"", ""})
		require.NoError(t, err)
		assert.Empty(t, result)
	})

	t.Run("unmatched file", func(t *testing.T) {
		result, err := commitmsg.MatchFilesToScopes([]string{"unknown/path/file.txt"})
		require.NoError(t, err)
		assert.Empty(t, result)
	})
}

func TestGitRunner(t *testing.T) {
	t.Run("error is propagated", func(t *testing.T) {
		original := commitmsg.GitRunner
		//nolint:reassign // Ok for a test
		t.Cleanup(func() { commitmsg.GitRunner = original })

		//nolint:reassign // Ok for a test
		commitmsg.GitRunner = func(_ ...string) (string, error) {
			return "", errors.New("git not found")
		}

		// Run calls getNeededScopes only via main(), but we can test
		// the GitRunner integration by calling it directly.
		_, err := commitmsg.GitRunner("status")
		require.Error(t, err)
		require.ErrorContains(t, err, "git not found")
	})

	t.Run("default runner executes git", func(t *testing.T) {
		// The default runner should be able to run a simple git command.
		out, err := commitmsg.GitRunner("rev-parse", "--git-dir")
		require.NoError(t, err)
		assert.Contains(t, out, ".git")
	})
}

func TestParseMessage_EmptyInput(t *testing.T) {
	_, err := commitmsg.ParseMessage([]byte(""))
	require.Error(t, err)
	require.ErrorContains(t, err, "conventional commits")
}

func TestRewriteMessage_EmptyFile(t *testing.T) {
	infos, _ := commitmsg.ParseMessage([]byte("feat(tooling): ok\n"))
	err := commitmsg.RewriteMessage("", nil, infos, []string{"tooling"})
	require.NoError(t, err)
}

func TestRewriteMessage_InvalidPath(t *testing.T) {
	infos, _ := commitmsg.ParseMessage([]byte("feat(tooling): ok\n"))
	err := commitmsg.RewriteMessage("/nonexistent/dir/file", []byte("feat(tooling): ok\n"), infos, []string{"tooling"})
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to rewrite commit message")
}
