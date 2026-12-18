// Package main parses a commit message from stdin and checks if it is valid against conventional commits rules.
package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/leodido/go-conventionalcommits"
	"github.com/leodido/go-conventionalcommits/parser"
)

var validScopes = []string{
	"database",      // database-related, including migrations
	"foundation",    // main application code, packages and server
	"general",       // general scope not tied to specific area
	"tooling",       // devops, ci/cd, build, githooks, release, etc.
	"translations",  // gettext translations
	"documentation", // documentation
}

var pathToScope = map[string]string{
	".claude/skills":                      "tooling",
	".editorconfig":                       "tooling",
	".git-templates/**":                   "tooling",
	".gitignore":                          "tooling",
	"AGENTS.md":                           "tooling",
	"LICENSE.md":                          "documentation",
	"CLAUDE.md":                           "tooling",
	"CODE_OF_CONDUCT.md":                  "documentation",
	"CONTRIBUTING.md":                     "documentation",
	"Makefile":                            "tooling",
	"README.md":                           "documentation",
	"SECURITY.md":                         "documentation",
	"**/README.md":                        "documentation",
	"cmd/analysis/funclayout/**":          "tooling",
	"cmd/githooks/**":                     "tooling",
	"cmd/inputs/**":                       "tooling",
	"cmd/locales-update/**":               "tooling",
	"cmd/server/**":                       "foundation",
	"cmd/xgettext/**":                     "tooling",
	"configs/**":                          "tooling",
	"db/migrations/**/*.sql":              "database",
	"deployments/**":                      "tooling",
	"go.mod":                              "foundation",
	"go.sum":                              "foundation",
	"internal/**":                         "foundation",
	"internal/pkg/db/repository/**/*.sql": "database",
	"locales/**/*.po":                     "translations",
	"locales/**/*.pot":                    "translations",
	"pkg/**":                              "foundation",
	"skills/**":                           "tooling",
	"thirdparty/**":                       "foundation",
}

// ErrInvalidScope is returned when the commit message contains a scope not in the valid list.
var ErrInvalidScope = errors.New("invalid scope")

func main() {
	var msgFile string
	var message []byte
	var err error
	if len(os.Args) > 1 {
		msgFile = os.Args[1]
		message, err = os.ReadFile(msgFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  Cannot read commit message file: %s\n", err.Error())
			os.Exit(1)
		}
	} else {
		message, err = os.ReadFile(os.Stdin.Name())
		if err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  Cannot read stdin: %s\n", err.Error())
			os.Exit(1)
		}
	}
	if err = Run(msgFile, message, getNeededScopes()); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}

// Run validates and fixes the commit message scopes.
// neededScopes maps scope names to the list of files that require that scope.
// If msgFile is non-empty and scopes need fixing, the file is rewritten.
func Run(msgFile string, message []byte, neededScopes map[string][]string) error {
	infos, err := ParseMessage(message)
	if err != nil {
		return err
	}
	scopes, err := ValidateScopes(infos)
	if err != nil {
		return err
	}
	return FixScopes(msgFile, message, infos, scopes, neededScopes)
}

// ParseMessage parses a conventional commit message and returns the parsed result.
func ParseMessage(message []byte) (*conventionalcommits.ConventionalCommit, error) {
	message = append(message, '\n')
	msg, err := parser.NewMachine(parser.WithTypes(conventionalcommits.TypesConventional)).Parse(message)
	if err != nil {
		return nil, fmt.Errorf("commit message does not respect conventional commits: %w", err)
	}
	infos, ok := msg.(*conventionalcommits.ConventionalCommit)
	if !ok {
		return nil, errors.New("commit message does not respect conventional commits")
	}
	return infos, nil
}

// ValidateScopes extracts scopes from the parsed commit and validates that each one
// is in the allowed list. Returns ErrInvalidScope if any scope is unknown.
func ValidateScopes(infos *conventionalcommits.ConventionalCommit) ([]string, error) {
	if infos.Scope == nil {
		empty := ""
		infos.Scope = &empty
	}
	invalids := make([]string, 0)
	scopes := make([]string, 0)
	for scope := range strings.SplitSeq(*infos.Scope, ",") {
		scope = strings.TrimSpace(scope)
		if scope == "" {
			continue
		}
		if !slices.Contains(validScopes, scope) {
			invalids = append(invalids, fmt.Sprintf("%q", scope))
		}
		if !slices.Contains(scopes, scope) {
			scopes = append(scopes, scope)
		}
	}
	if len(invalids) > 0 {
		return nil, fmt.Errorf(
			"%w: [%s], must be one or more of [%s]",
			ErrInvalidScope,
			strings.Join(invalids, ", "), strings.Join(validScopes, ", "),
		)
	}
	return scopes, nil
}

// FixScopes compares provided scopes with needed scopes: auto-adds missing ones,
// auto-removes extras, and rewrites the commit message file if changes are needed.
// "general" is always allowed as an extra scope.
func FixScopes(
	msgFile string,
	message []byte,
	infos *conventionalcommits.ConventionalCommit,
	scopes []string,
	neededScopes map[string][]string,
) error {
	neededKeys := slices.Collect(maps.Keys(neededScopes))

	// Collect missing scopes.
	var added []string
	for scope := range neededScopes {
		if !slices.Contains(scopes, scope) {
			added = append(added, scope)
		}
	}

	// Collect extra scopes ("general" is always allowed).
	var removed []string
	for _, scope := range scopes {
		if scope != "general" && !slices.Contains(neededKeys, scope) {
			removed = append(removed, scope)
		}
	}

	if len(added) == 0 && len(removed) == 0 {
		return nil
	}

	// Build the final scope list: (provided - removed) + added.
	final := make([]string, 0, len(scopes)+len(added))
	for _, s := range scopes {
		if !slices.Contains(removed, s) {
			final = append(final, s)
		}
	}
	final = append(final, added...)
	slices.Sort(final)

	if len(added) > 0 {
		fmt.Fprintf(os.Stderr, "ℹ️  Auto-added scopes: %s\n", strings.Join(added, ", "))
	}
	if len(removed) > 0 {
		fmt.Fprintf(os.Stderr, "ℹ️  Auto-removed scopes: %s\n", strings.Join(removed, ", "))
	}
	fmt.Fprintf(os.Stderr, "ℹ️  Final scopes: %s\n", strings.Join(final, ", "))

	return RewriteMessage(msgFile, message, infos, final)
}

// RewriteMessage rewrites the commit message file with the given scopes.
func RewriteMessage(
	msgFile string,
	message []byte,
	infos *conventionalcommits.ConventionalCommit,
	scopes []string,
) error {
	if msgFile == "" {
		return nil
	}

	// Build new header: type(scope1, scope2)[!]: description, or
	// type[!]: description when no scope is left.
	excl := ""
	if infos.Exclamation {
		excl = "!"
	}
	scope := ""
	if len(scopes) > 0 {
		scope = "(" + strings.Join(scopes, ", ") + ")"
	}
	newHeader := fmt.Sprintf("%s%s%s: %s", infos.Type, scope, excl, infos.Description)

	// Replace first line, keep the rest as-is.
	raw := string(message)
	firstNL := strings.IndexByte(raw, '\n')
	var newMsg string
	if firstNL >= 0 {
		newMsg = newHeader + raw[firstNL:]
	} else {
		newMsg = newHeader + "\n"
	}

	if err := os.WriteFile(msgFile, []byte(newMsg), 0o600); err != nil {
		return fmt.Errorf("failed to rewrite commit message: %w", err)
	}
	return nil
}

// MatchFilesToScopes maps a list of file paths to their required scopes
// based on the pathToScope glob rules.
func MatchFilesToScopes(files []string) (map[string][]string, error) {
	neededScopes := make(map[string][]string)
	for _, file := range files {
		if file == "" {
			continue
		}
		for glob, scope := range pathToScope {
			matches, err := doublestar.PathMatch(glob, file)
			if err != nil {
				return nil, fmt.Errorf("failed matching glob pattern '%s' to file '%s': %w", glob, file, err)
			}
			if matches {
				neededScopes[scope] = append(neededScopes[scope], file)
			}
		}
	}
	return neededScopes, nil
}

// GitRunner executes a git command and returns its stdout output.
// Override in tests to avoid real git calls.
var GitRunner = defaultGitRunner

func getNeededScopes() map[string][]string {
	out, err := GitRunner("diff", "--cached", "--name-only")
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠️  %s\n", err.Error())
		os.Exit(1)
	}
	files := strings.Split(out, "\n")
	neededScopes, err := MatchFilesToScopes(files)
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠️  %s\n", err.Error())
		os.Exit(1)
	}
	return neededScopes
}

func defaultGitRunner(args ...string) (string, error) {
	bin, err := exec.LookPath("git")
	if err != nil {
		return "", fmt.Errorf("failed to find git: %w", err)
	}

	//nolint:noctx // It's ok for a tool.
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		//nolint:errorlint // Error is not wrapped
		if exitError, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("git command failed: %s\n%s", err.Error(), string(exitError.Stderr))
		}
		return "", fmt.Errorf("git command failed: %s", err.Error())
	}
	return string(out), nil
}
