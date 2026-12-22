// Package main runs the needed checks for a commit.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

var pathToLinters = map[string][]string{
	"cmd/**":                              {"go-lint"},
	"go.mod":                              {"license-check"},
	"go.sum":                              {"license-check"},
	"internal/pkg/db/repository/**/*.sql": {"sql-lint"},
	"internal/**":                         {"go-lint"},
	"pkg/**":                              {"go-lint"},
	"pkg/integration/**":                  {"sdk-lint"},
	"pkg/api/**":                          {"sdk-lint"},
}

// generatedSuffixes are the suffixes of generated files. They are
// gitignored and rebuilt by `make generate`, so they must never be
// committed, on any branch.
var generatedSuffixes = []string{".gen.go", ".sql.go", ".enum.go", ".pb.go"}

// committedGenerated are the generated files committed all the same: the
// Go client of pkg/api, consumed with go get, which runs no generator
// (make api-client).
var committedGenerated = []string{"pkg/api/client.gen.go"}

type checkForbiddenFun func(path string) error

var forbiddenFiles = map[string]checkForbiddenFun{
	"CHANGELOG.md": func(_ string) error {
		return errors.New("the main pipeline regenerates it after each merge")
	},
}

func main() {
	checkBranch()
	checkGenerated()
	checkForbidden()
	runLinters()
}

func checkBranch() {
	fmt.Fprintln(os.Stdout, "\n>> Checking the branch")
	branch := strings.TrimSpace(git("rev-parse", "--abbrev-ref", "HEAD"))
	if branch == "main" || branch == "next" {
		fmt.Fprintf(
			os.Stderr,
			"⚠️  Committing on %s is not allowed: every change goes through a pull request.\n",
			branch,
		)
		fmt.Fprintln(os.Stderr, "Move your work to a branch with: git switch -c <branch>")
		os.Exit(1)
	}
	fmt.Fprintf(os.Stdout, "👍  Committing on %s\n", branch)
}

func checkGenerated() {
	fmt.Fprintln(os.Stdout, "\n>> Checking for generated files")
	// Added, copied, modified or renamed only: removing a generated file
	// from the index is allowed.
	out := git("diff", "--cached", "--name-only", "--diff-filter=ACMR")
	var found []string
	for line := range strings.SplitSeq(out, "\n") {
		file := strings.TrimSpace(line)
		if file == "" || slices.Contains(committedGenerated, file) {
			continue
		}
		for _, suffix := range generatedSuffixes {
			if strings.HasSuffix(file, suffix) {
				found = append(found, file)
				break
			}
		}
	}
	if len(found) == 0 {
		fmt.Fprintln(os.Stdout, "👍  No generated files committed")
		return
	}
	fmt.Fprintln(os.Stderr, "⚠️  Generated files must not be committed, `make generate` rebuilds them:")
	for _, file := range found {
		fmt.Fprintf(os.Stderr, "    %s\n", file)
	}
	fmt.Fprintln(os.Stderr, "Unstage them with: git rm --cached <file>")
	os.Exit(1)
}

func checkForbidden() {
	fmt.Fprintln(os.Stdout, "\n>> Checking for forbidden files")
	for _, file := range getChangedFiles() {
		for forbiddenFile, checker := range forbiddenFiles {
			if file != forbiddenFile {
				continue
			}
			if err := checker(file); err != nil {
				fmt.Fprintf(
					os.Stderr,
					"⚠️  You're trying to commit %q which is forbidden because: %s\n",
					file,
					err.Error(),
				)
				os.Exit(1)
			}
		}
	}
	fmt.Fprintln(os.Stdout, "👍  All committed files allowed")
}

func runLinters() {
	fmt.Fprintln(os.Stdout, "\n>> Running required linters")
	neededLinters := getNeededLinters()
	if len(neededLinters) != 0 {
		runMake(neededLinters...)
	}
	fmt.Fprintf(os.Stdout, "👍  Linters [%s] success\n", strings.Join(neededLinters, ", "))
}

func getNeededLinters() []string {
	linters := make([]string, 0)
	for _, file := range getChangedFiles() {
		for glob, fileLinters := range pathToLinters {
			matches, err := doublestar.PathMatch(glob, file)
			if err != nil {
				fmt.Fprintf(
					os.Stderr,
					"⚠️  Failed matching glob pattern '%s' to file '%s': %s\n",
					glob,
					file,
					err.Error(),
				)
				os.Exit(1)
			}
			if matches {
				for _, linter := range fileLinters {
					if !slices.Contains(linters, linter) {
						linters = append(linters, linter)
					}
				}
			}
		}
	}
	return linters
}

func git(args ...string) string {
	git, err := exec.LookPath("git")
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠️  Failed to get git path: %s\n", err.Error())
		os.Exit(1)
	}

	//nolint:noctx // It's ok for a tool.
	out, err := exec.Command(git, args...).Output()
	if err != nil {
		//nolint:errorlint // Error is not wrapped
		if exitError, ok := err.(*exec.ExitError); ok {
			fmt.Fprintf(os.Stderr, "⚠️  Failed to run git command: %s\n%s\n", err.Error(), string(exitError.Stderr))
		} else {
			fmt.Fprintf(os.Stderr, "⚠️  Failed to run git command: %s\n%s\n", err.Error(), string(out))
		}
		os.Exit(1)
	}
	return string(out)
}

func runMake(targets ...string) {
	cmdPath, err := exec.LookPath("make")
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠️  Failed to get make path: %s\n", err.Error())
		os.Exit(1)
	}
	cores := runtime.NumCPU()
	if cores > 1 {
		cores--
	}
	args := []string{"-j", strconv.Itoa(cores)}
	args = append(args, targets...)

	//nolint:noctx // It's ok for a tool.
	cmd := exec.Command(cmdPath, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err = cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "⚠️  Failed to run make command: %s\n", err.Error())
		os.Exit(1)
	}
}

func getChangedFiles() []string {
	files := make([]string, 0)
	for line := range strings.SplitSeq(git("diff", "--cached", "--name-only"), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			files = append(files, line)
		}
	}
	return files
}
