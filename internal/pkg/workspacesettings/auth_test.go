package workspacesettings_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_Preview_AllowedEmailDomains(t *testing.T) {
	ws := types.NewIDV7Random()
	preview := func(t *testing.T, v string) (*string, error) {
		t.Helper()
		i, m := getInstance(t)
		expectPlan(m, nil)
		changes, err := i.Preview(t.Context(), ws, []workspacesettings.Change{
			{Key: workspacesettings.AllowedEmailDomains, Value: new(v)},
		})
		if err != nil {
			return nil, err
		}
		require.Len(t, changes, 1)
		return changes[0].Value, nil
	}

	for in, want := range map[string]string{
		"example.com":                       "example.com",
		" Example.COM. ":                    "example.com",
		"b.com, a.com\na.com;@c.com\tb.com": "a.com,b.com,c.com",
		"bücher.de":                         "xn--bcher-kva.de",
		"eu.example.com example.com":        "eu.example.com,example.com",
		"example.com,,, ,":                  "example.com",
	} {
		t.Run("normalizes "+in, func(t *testing.T) {
			got, err := preview(t, in)
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Equal(t, want, *got)
		})
	}

	t.Run("empty is a reset that allows all", func(t *testing.T) {
		got, err := preview(t, " , ")
		require.NoError(t, err)
		assert.Nil(t, got)
	})

	for _, in := range []string{"localhost", "exa mple", "foo@", "a..com", "-bad-.com"} {
		t.Run("refuses "+in, func(t *testing.T) {
			_, err := preview(t, in)
			require.ErrorIs(t, err, workspacesettings.ErrInvalidValue)
		})
	}

	t.Run("refuses more than 100 domains", func(t *testing.T) {
		domains := make([]string, 101)
		for n := range domains {
			domains[n] = "d" + strings.Repeat("x", n) + ".com"
		}
		_, err := preview(t, strings.Join(domains, ","))
		require.ErrorIs(t, err, workspacesettings.ErrInvalidValue)
	})

	t.Run("saves nothing", func(t *testing.T) {
		i, m := getInstance(t)
		expectPlan(m, nil)
		// No write expectation: pgxmock fails on any query.
		_, err := i.Preview(t.Context(), ws, []workspacesettings.Change{
			{Key: workspacesettings.AllowedEmailDomains, Value: new("example.com")},
		})
		require.NoError(t, err)
		require.NoError(t, m.write.ExpectationsWereMet())
	})
}

func TestInstance_EmailDomains(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("none stored allows all", func(t *testing.T) {
		i, m := getInstance(t)
		expectRows(t, m, pgxmock.NewRows(settingColumns))
		domains, err := i.EmailDomains(t.Context(), ws)
		require.NoError(t, err)
		assert.Nil(t, domains)
	})

	t.Run("stored ones are split and checked", func(t *testing.T) {
		i, m := getInstance(t)
		stored := func() *pgxmock.Rows {
			return pgxmock.NewRows(settingColumns).AddRow(
				ws, string(workspacesettings.AllowedEmailDomains), "bar.com,example.com", time.Now(), types.NullIDV7{},
			)
		}
		expectRows(t, m, stored())
		domains, err := i.EmailDomains(t.Context(), ws)
		require.NoError(t, err)
		assert.Equal(t, []string{"bar.com", "example.com"}, domains)

		expectRows(t, m, stored())
		allowed, err := i.EmailAllowed(t.Context(), ws, "jo@Example.com")
		require.NoError(t, err)
		assert.True(t, allowed)
	})
}

func TestEmailDomainAllowed(t *testing.T) {
	domains := []string{"example.com", "xn--bcher-kva.de"}
	for email, want := range map[string]bool{
		"jo@example.com":    true,
		"jo@EXAMPLE.com":    true,
		"jo@bücher.de":      true,
		"jo@eu.example.com": false,
		"jo@example.org":    false,
		"no-at-sign":        false,
		"a@b@example.com":   true,
		"jo@notexample.com": false,
	} {
		assert.Equal(t, want, workspacesettings.EmailDomainAllowed(domains, email), email)
	}
	assert.True(t, workspacesettings.EmailDomainAllowed(nil, "anyone@anywhere.org"), "no domains allow all")
}

func TestSplitDomains(t *testing.T) {
	assert.Nil(t, workspacesettings.SplitDomains(""))
	assert.Equal(t, []string{"a.com", "b.com"}, workspacesettings.SplitDomains("a.com,b.com"))
}

func TestEmailDomain(t *testing.T) {
	for email, want := range map[string]string{
		"Jane@Example.COM":   "example.com",
		"a@b@bücher.example": "xn--bcher-kva.example",
		"jane@localhost":     "",
		"no email":           "",
	} {
		got, ok := workspacesettings.EmailDomain(email)
		assert.Equal(t, want, got, email)
		assert.Equal(t, want != "", ok, email)
	}
}
