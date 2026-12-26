package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/github/go-spdx/v2/spdxexp"
	"github.com/google/go-licenses/v2/licenses"
	"golang.org/x/mod/module"

	"busypeople.tech/server/internal/pkg/licences"
)

// ownModules is the prefix of our own modules, left out of the list.
const ownModules = "busypeople.tech/"

// ErrNoText is returned for a package shipped without a licence text.
var ErrNoText = errors.New("no licence text: add it from its README or repository, at this version, " +
	"to cmd/licences/reviewed.go")

var (
	// binaries are the commands released (RELEASED in the Makefile).
	binaries = []string{"./cmd/server", "./cmd/sfu", "./cmd/turn"}
	// platforms are those the binaries are released for (PLATFORMS in the
	// Makefile): some modules are only compiled in on one of them, and the
	// list must not depend on the machine that generates it.
	platforms = []string{
		"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64", "windows/amd64", "windows/arm64",
	}
	licenceFile = regexp.MustCompile(`(?i)^((un)?licen[cs]e|copying)([-._].*)?$`)
	noticeFile  = regexp.MustCompile(`(?i)^notice([-._].*)?$`)
)

// Module is a Go module compiled in a binary.
type Module struct {
	Path    string  `json:"Path"`
	Version string  `json:"Version"`
	Dir     string  `json:"Dir"`
	Replace *Module `json:"Replace"`
	// Packages are the directories of its packages compiled in.
	Packages []string `json:"-"`
}

// Modules lists the modules compiled in commands, on any platform, and the
// Go standard library.
func Modules(ctx context.Context, root string, commands []string, reviewed *Reviewed) ([]licences.Licence, error) {
	classifier, err := licenses.NewClassifier()
	if err != nil {
		return nil, fmt.Errorf("failed to load the known licences: %w", err)
	}
	modules, err := compiled(ctx, root, commands)
	if err != nil {
		return nil, err
	}
	std, err := standardLibrary(ctx, root)
	if err != nil {
		return nil, err
	}
	list := []licences.Licence{std}
	var errs []error
	for _, path := range slices.Sorted(maps.Keys(modules)) {
		l, errModule := ModuleLicence(classifier, *modules[path], reviewed)
		if errModule != nil {
			errs = append(errs, errModule)
			continue
		}
		list = append(list, l)
	}
	return list, errors.Join(errs...)
}

// ModuleLicence reads the licences that cover the packages of a module
// compiled in, and their notices, from its files, or from the reviewed list
// when it has none.
func ModuleLicence(
	classifier licenses.Classifier,
	m Module,
	reviewed *Reviewed,
) (licences.Licence, error) {
	id := m.Path + "@" + m.Version
	if m.Replace != nil {
		return licences.Licence{}, fmt.Errorf("%s: replaced by %s: tell what changed in it", id, m.Replace.Path)
	}
	out := licences.Licence{Name: m.Path, Version: m.Version, Source: moduleSource(m.Path, m.Version)}
	if r, ok := reviewed.Get(m.Path, m.Version); ok {
		out.Licence, out.Text = r.Licence, withSource(r.Licence, r.Text, out.Source)
		return out, nil
	}
	texts, notices, names := []string{}, []string{}, []string{}
	for _, dir := range m.Packages {
		found, err := covering(classifier, dir, m.Dir)
		if err != nil {
			return licences.Licence{}, fmt.Errorf("%s: %w", id, err)
		}
		if len(found.names) == 0 {
			return licences.Licence{}, fmt.Errorf("%s: %w", id, ErrNoText)
		}
		texts, notices = appendNew(texts, found.texts), appendNew(notices, found.notices)
		names = appendNew(names, found.names)
	}
	slices.Sort(names)
	text, err := join(m.Dir, append(texts, notices...))
	if err != nil {
		return licences.Licence{}, fmt.Errorf("%s: %w", id, err)
	}
	out.Licence = strings.Join(names, " AND ")
	out.Text = withSource(out.Licence, text, out.Source)
	return out, nil
}

// files are the licence files that cover a package, and their licences.
type files struct {
	texts, notices, names []string
}

// covering finds the licence of a package as go-licenses does (the first
// file recognized, from its directory up to its module's), with the other
// licence files beside it, and the notices on the way. A README is not a
// licence text.
func covering(classifier licenses.Classifier, dir, moduleDir string) (files, error) {
	candidates, err := licenses.FindCandidates(dir, moduleDir)
	if err != nil {
		return files{}, fmt.Errorf("failed to find the licence files: %w", err)
	}
	var out files
	in := ""
	for _, path := range candidates {
		name := filepath.Base(path)
		switch {
		case filepath.Ext(name) == ".go":
		case noticeFile.MatchString(name):
			out.notices = append(out.notices, path)
		case licenceFile.MatchString(name) && (in == "" || in == filepath.Dir(path)):
			found, errID := classifier.Identify(path)
			if errID != nil {
				return files{}, fmt.Errorf("failed to read a licence: %w", errID)
			}
			if len(found) == 0 {
				continue
			}
			in = filepath.Dir(path)
			out.texts = append(out.texts, path)
			for _, l := range found {
				out.names = appendNew(out.names, []string{l.Name})
			}
		}
	}
	return out, nil
}

// join puts files one after the other, each named, relative to dir, when
// there are several.
func join(dir string, paths []string) (string, error) {
	var b strings.Builder
	for n, path := range paths {
		text, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("failed to read a licence: %w", err)
		}
		if len(paths) > 1 {
			rel, errRel := filepath.Rel(dir, path)
			if errRel != nil {
				return "", fmt.Errorf("failed to name a licence: %w", errRel)
			}
			if n > 0 {
				b.WriteString("\n")
			}
			fmt.Fprintf(&b, "==== %s ====\n\n", filepath.ToSlash(rel))
		}
		b.WriteString(clean(string(text)))
	}
	return b.String(), nil
}

// clean ends a text with one line break, in Unix form.
func clean(text string) string {
	return strings.Trim(strings.ReplaceAll(text, "\r\n", "\n"), "\n") + "\n"
}

// withSource adds to a text under the MPL where to get the source, which
// that licence requires.
func withSource(licence, text, source string) string {
	if !strings.Contains(licence, "MPL-") {
		return text
	}
	return text + "\n==== Source code ====\n\nThe source code of this version, unmodified, is available at " +
		source + "\n"
}

// checkSPDX refuses what is not an SPDX expression.
func checkSPDX(licence string) error {
	ids, err := spdxexp.ExtractLicenses(licence)
	if err != nil {
		return fmt.Errorf("%q is not an SPDX expression: %w", licence, err)
	}
	if ok, invalid := spdxexp.ValidateLicenses(ids); !ok {
		return fmt.Errorf("unknown SPDX licences %q", invalid)
	}
	return nil
}

// compiled lists the modules compiled in commands, by path.
func compiled(ctx context.Context, root string, commands []string) (map[string]*Module, error) {
	out := map[string]*Module{}
	for _, platform := range platforms {
		goos, goarch, _ := strings.Cut(platform, "/")
		args := append([]string{"list", "-deps", "-json=Dir,Module"}, commands...)
		raw, err := goCommand(ctx, root, []string{"GOOS=" + goos, "GOARCH=" + goarch, "CGO_ENABLED=0"}, args...)
		if err != nil {
			return nil, err
		}
		for dec := json.NewDecoder(bytes.NewReader(raw)); ; {
			var p struct {
				Dir    string  `json:"Dir"`
				Module *Module `json:"Module"`
			}
			if err = dec.Decode(&p); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				return nil, fmt.Errorf("failed to read the packages compiled: %w", err)
			}
			if p.Module == nil || strings.HasPrefix(p.Module.Path, ownModules) {
				continue
			}
			m := out[p.Module.Path]
			if m == nil {
				m = p.Module
				out[m.Path] = m
			}
			m.Packages = appendNew(m.Packages, []string{p.Dir})
		}
	}
	// The order of go list depends on the platform's own packages: the
	// module's own licence comes first, then those of its directories.
	for _, m := range out {
		slices.Sort(m.Packages)
		slices.SortStableFunc(m.Packages, func(a, b string) int {
			return strings.Count(a, string(filepath.Separator)) - strings.Count(b, string(filepath.Separator))
		})
	}
	return out, nil
}

// standardLibrary is the Go standard library and runtime, compiled in every
// binary, which go-licenses leaves out.
func standardLibrary(ctx context.Context, root string) (licences.Licence, error) {
	raw, err := goCommand(ctx, root, nil, "env", "GOVERSION", "GOROOT")
	if err != nil {
		return licences.Licence{}, err
	}
	version, goroot, _ := strings.Cut(strings.TrimSpace(string(raw)), "\n")
	version, _, _ = strings.Cut(version, " ")
	for _, dir := range []string{goroot, filepath.Dir(goroot)} { // Some packages of Go move the file up.
		text, errRead := os.ReadFile(filepath.Join(dir, "LICENSE"))
		if errRead != nil {
			continue
		}
		return licences.Licence{
			Name: "Go standard library", Version: version, Licence: "BSD-3-Clause",
			Source: "https://github.com/golang/go/tree/" + version, Text: clean(string(text)),
		}, nil
	}
	return licences.Licence{}, fmt.Errorf("the Go standard library: %w", ErrNoText)
}

func goCommand(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir, cmd.Env, cmd.Stderr = dir, append(os.Environ(), env...), &stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s failed: %w: %s", args[0], err, stderr.String())
	}
	return raw, nil
}

// moduleSource is where the source of a module's version is: its tag or
// commit on GitHub, or its page on pkg.go.dev.
func moduleSource(path, version string) string {
	parts := strings.Split(path, "/")
	if parts[0] != "github.com" || len(parts) < 3 {
		return "https://pkg.go.dev/" + path + "@" + version
	}
	repo := "https://" + strings.Join(parts[:3], "/") + "/tree/"
	if module.IsPseudoVersion(version) {
		if rev, err := module.PseudoVersionRev(version); err == nil {
			return repo + rev
		}
	}
	// The tags of a module in a directory start with it, without /v2.
	prefix, _, _ := module.SplitPathVersion(path)
	dir := strings.TrimPrefix(strings.TrimPrefix(prefix, strings.Join(parts[:3], "/")), "/")
	if dir != "" {
		dir += "/"
	}
	return repo + dir + strings.TrimSuffix(version, "+incompatible")
}

// appendNew appends the values list does not have.
func appendNew(list, values []string) []string {
	for _, v := range values {
		if !slices.Contains(list, v) {
			list = append(list, v)
		}
	}
	return list
}
