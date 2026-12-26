package main_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-licenses/v2/licenses"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	licencesCmd "busypeople.tech/server/cmd/licences"
	"busypeople.tech/server/internal/pkg/licences"
)

// write writes files in a new directory, by path.
func write(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	return dir
}

func TestModuleLicence(t *testing.T) {
	classifier, err := licenses.NewClassifier()
	require.NoError(t, err)
	mit, err := os.ReadFile("reviewed/toggle-selection.txt")
	require.NoError(t, err)
	read := func(t *testing.T, path string, files map[string]string, packages ...string) (licences.Licence, error) {
		t.Helper()
		reviewed, errReviewed := licencesCmd.NewReviewed()
		require.NoError(t, errReviewed)
		m := licencesCmd.Module{Path: path, Version: "v1.2.1", Dir: write(t, files)}
		for _, p := range packages {
			m.Packages = append(m.Packages, filepath.Join(m.Dir, p))
		}
		return licencesCmd.ModuleLicence(classifier, m, reviewed)
	}

	t.Run("its licence, then its notice", func(t *testing.T) {
		l, errRead := read(t, "github.com/example/module/sub/v2", map[string]string{
			"LICENSE": string(mit), "NOTICE": "Thanks", "license.go": "package x", "a/a.go": "package a",
		}, "a")
		require.NoError(t, errRead)
		assert.Equal(t, licences.Licence{
			Name: "github.com/example/module/sub/v2", Version: "v1.2.1", Licence: "MIT",
			Source: "https://github.com/example/module/tree/sub/v1.2.1",
			Text:   "==== LICENSE ====\n\n" + string(mit) + "\n==== NOTICE ====\n\nThanks\n",
		}, l)
	})

	t.Run("without a licence, fails", func(t *testing.T) {
		_, errRead := read(t, "example.com/none", map[string]string{"a.go": "package a"}, ".")
		require.ErrorIs(t, errRead, licencesCmd.ErrNoText)
		require.ErrorContains(t, errRead, "example.com/none@v1.2.1")
	})

	t.Run("a README is not a licence text", func(t *testing.T) {
		_, errRead := read(t, "example.com/readme", map[string]string{"README.md": string(mit)}, ".")
		require.ErrorIs(t, errRead, licencesCmd.ErrNoText)
	})

	t.Run("a package outside the licensed directory fails", func(t *testing.T) {
		_, errRead := read(t, "example.com/partly", map[string]string{
			"a/LICENSE": string(mit), "b/b.go": "package b",
		}, "a", "b")
		require.ErrorIs(t, errRead, licencesCmd.ErrNoText)
	})

	t.Run("the reviewed text, for the version reviewed", func(t *testing.T) {
		l, errRead := read(t, "github.com/segmentio/asm", map[string]string{"a.go": "package a"}, ".")
		require.NoError(t, errRead)
		assert.Equal(t, "MIT-0", l.Licence)
		assert.Contains(t, l.Text, "MIT No Attribution")
	})

	t.Run("a replaced module must tell its changes", func(t *testing.T) {
		reviewed, errReviewed := licencesCmd.NewReviewed()
		require.NoError(t, errReviewed)
		_, errRead := licencesCmd.ModuleLicence(classifier, licencesCmd.Module{
			Path: "example.com/a", Version: "v1.0.0", Replace: &licencesCmd.Module{Path: "example.com/fork"},
		}, reviewed)
		require.ErrorContains(t, errRead, "example.com/fork")
	})
}

func TestValidate(t *testing.T) {
	valid := licences.Licence{Name: "a", Version: "1", Licence: "MIT OR Apache-2.0", Text: "text"}
	require.NoError(t, licencesCmd.Validate([]licences.Licence{valid}))

	noText, unknown, unnamed := valid, valid, valid
	noText.Text = " \n"
	unknown.Licence = "Whatever-1.0"
	unnamed.Name = ""
	require.ErrorIs(t, licencesCmd.Validate([]licences.Licence{noText}), licencesCmd.ErrNoText)
	require.Error(t, licencesCmd.Validate([]licences.Licence{unknown}))
	require.Error(t, licencesCmd.Validate([]licences.Licence{unnamed}))
	require.ErrorContains(t, licencesCmd.Validate([]licences.Licence{valid, valid}), "twice")
}

func TestReviewed_Unused(t *testing.T) {
	reviewed, err := licencesCmd.NewReviewed()
	require.NoError(t, err)
	_, ok := reviewed.Get("format", "0.2.2")
	assert.True(t, ok)
	_, ok = reviewed.Get("format", "9.9.9")
	assert.False(t, ok, "another version must be reviewed")
	err = reviewed.Unused()
	require.ErrorContains(t, err, "toggle-selection@1.0.6")
	assert.NotContains(t, err.Error(), "format@")
}

// The assets of the repository, with a package of the bundles left without
// a text.
func TestAssets_MissingText(t *testing.T) {
	files := map[string]string{}
	for _, name := range []string{
		"thirdparty/swagger/VERSION", "thirdparty/swagger/LICENSE", "thirdparty/swagger/NOTICE",
		"thirdparty/commonpasswords/VERSION", "thirdparty/commonpasswords/LICENSE",
		"internal/pkg/customemoji/standard_shortcodes.txt",
	} {
		raw, err := os.ReadFile(filepath.Join("../..", name))
		require.NoError(t, err)
		files[name] = string(raw)
	}
	files["thirdparty/swagger/VERSION"] = "1.0.0\n"
	assets := func(t *testing.T, packages string) ([]licences.Licence, error) {
		t.Helper()
		reviewed, err := licencesCmd.NewReviewed()
		require.NoError(t, err)
		files["thirdparty/swagger-packages.json"] = packages
		return licencesCmd.Assets(write(t, files), reviewed)
	}

	list, err := assets(t, `{"version":"1.0.0","packages":[{"name":"x","version":"1","licence":"MIT"}]}`)
	require.NoError(t, err)
	err = licencesCmd.Validate(list)
	require.ErrorIs(t, err, licencesCmd.ErrNoText)
	require.ErrorContains(t, err, "x@1")

	_, err = assets(t, `{"version":"0.9.0","packages":[]}`)
	require.ErrorContains(t, err, "update_swagger_ui", "the packages of another release")
}
