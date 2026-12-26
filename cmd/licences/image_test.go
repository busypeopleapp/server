package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	licencesCmd "busypeople.tech/server/cmd/licences"
	"busypeople.tech/server/internal/pkg/licences"
)

func TestText(t *testing.T) {
	line := "================================================================================\n"
	assert.Equal(t, line+
		"a v1\nLicence: MIT\nSource: https://example.com/a\nChanges: Only a part.\n"+line+"\nText of a\n\n"+
		line+"b v2\nLicence: ISC\n"+line+"\nText of b\n\n",
		licencesCmd.Text([]licences.Licence{
			{
				Name: "a", Version: "v1", Licence: "MIT", Source: "https://example.com/a",
				Modification: "Only a part.", Text: "Text of a\n",
			},
			{Name: "b", Version: "v2", Licence: "ISC", Text: "Text of b\n"},
		}))
}
