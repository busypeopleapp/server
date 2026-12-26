package licences_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/licences"
)

func TestAll(t *testing.T) {
	list, err := licences.All()
	require.NoError(t, err)
	byName := map[string]licences.Licence{}
	for _, l := range list {
		id := l.Name + "@" + l.Version
		assert.NotEmpty(t, l.Name, id)
		assert.NotEmpty(t, l.Version, id)
		assert.NotEmpty(t, l.Licence, id)
		assert.NotEmpty(t, strings.TrimSpace(l.Text), id)
		// Nothing of the machine that built it.
		assert.NotContains(t, l.Text+l.Source, "pkg/mod", id)
		if strings.Contains(l.Licence, "MPL-") {
			assert.Contains(t, l.Text, "is available at "+l.Source, id)
		}
		byName[l.Name] = l
	}

	sorted := slices.Clone(list)
	licences.Sort(sorted)
	assert.Equal(t, sorted, list)

	// Every kind of package is there, those of one platform only too.
	for _, name := range []string{
		"Go standard library", "github.com/gorilla/mux", "github.com/pion/turn/v5", "github.com/prometheus/procfs",
		"github.com/klauspost/cpuid/v2", "github.com/segmentio/asm", "swagger-ui-dist", "react", "tachyons-sass",
		"SecLists", "emojibase-data",
	} {
		assert.Contains(t, byName, name)
	}
	swagger := byName["swagger-ui-dist"]
	assert.Contains(t, swagger.Text, "SmartBear Software", "its NOTICE")
	assert.Contains(t, swagger.Modification, "swagger-initializer.js")
	assert.Contains(t, swagger.Modification, "index.html")
}

func TestSort(t *testing.T) {
	list := []licences.Licence{{Name: "b"}, {Name: "a", Version: "2"}, {Name: "C"}, {Name: "a", Version: "1"}}
	licences.Sort(list)
	assert.Equal(t, []licences.Licence{
		{Name: "a", Version: "1"}, {Name: "a", Version: "2"}, {Name: "b"}, {Name: "C"},
	}, list)
}

func TestDecode_Invalid(t *testing.T) {
	_, err := licences.Decode("not a list")
	require.Error(t, err)
}
