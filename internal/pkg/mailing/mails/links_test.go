package mails_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
)

func Test_ActivationPath(t *testing.T) {
	assert.Equal(t, "/activate/a%20b?locale=en_US", mails.ActivationPath("a b", i18n.DefaultLocale))
}
