package i18n_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
)

func TestGetFromAcceptLanguage(t *testing.T) {
	enus, err := i18n.Get(repository.LocaleEnUS)
	require.NoError(t, err)
	frfr, err := i18n.Get(repository.LocaleFrFR)
	require.NoError(t, err)

	tests := []struct {
		value string
		want  i18n.Locale
	}{
		{
			value: "   ",
			want:  i18n.DefaultLocale,
		},
		{
			value: "omelette du fromage",
			want:  i18n.DefaultLocale,
		},
		{
			value: "en-US,fr-FR;q=0.8,de;q=0.7",
			want:  enus,
		},
		{
			value: "q  = 0.1;fr,fr_BE.utf8;q=0.896",
			want:  frfr,
		},
		{
			value: "  en  ",
			want:  enus,
		},
		{
			value: "*     ;    q=1,FR-FR.UTF-8;q=0.1,de;q=0.7,fr_*",
			want:  frfr,
		},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			if got := i18n.GetFromAcceptLanguage(tt.value); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseAcceptLanguage() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseAcceptLanguage(t *testing.T) {
	tests := []struct {
		value string
		want  []i18n.AcceptedLanguage
	}{
		{
			value: "   ",
			want:  []i18n.AcceptedLanguage{},
		},
		{
			value: "omelette du fromage",
			want:  []i18n.AcceptedLanguage{},
		},
		{
			value: "en-US,fr-FR;q=0.8,de;q=0.7",
			want: []i18n.AcceptedLanguage{
				{Language: "en", Country: "us", Score: 1000},
				{Language: "fr", Country: "fr", Score: 800},
				{Language: "de", Country: "*", Score: 700},
			},
		},
		{
			value: "q  = 0.1;fr,fr_BE.utf8;q=0.896",
			want: []i18n.AcceptedLanguage{
				{Language: "fr", Country: "be", Score: 896},
				{Language: "fr", Country: "*", Score: 100},
			},
		},
		{
			value: "  en  ",
			want: []i18n.AcceptedLanguage{
				{Language: "en", Country: "*", Score: 1000},
			},
		},
		{
			value: "*     ;    q=1,FR-FR.UTF-8;q=0.1,de;q=0.7,fr_*",
			want: []i18n.AcceptedLanguage{
				{Language: "*", Country: "*", Score: 1000},
				{Language: "fr", Country: "*", Score: 1000},
				{Language: "de", Country: "*", Score: 700},
				{Language: "fr", Country: "fr", Score: 100},
			},
		},
		{
			value: "fr;something=else",
			want: []i18n.AcceptedLanguage{
				{Language: "fr", Country: "*", Score: 1000},
			},
		},
		{
			value: "fr;q=invalid",
			want: []i18n.AcceptedLanguage{
				{Language: "fr", Country: "*", Score: 1000},
			},
		},
		{
			value: "fr;q=5.36",
			want: []i18n.AcceptedLanguage{
				{Language: "fr", Country: "*", Score: 1000},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			if got := i18n.ParseAcceptLanguage(tt.value); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseAcceptLanguage() = %v, want %v", got, tt.want)
			}
		})
	}
}
