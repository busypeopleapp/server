package users_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/users"
)

func Test_Names_DisplayName(t *testing.T) {
	named := users.Names{FirstName: new("Ada"), LastName: new("Lovelace"), NickName: new("Countess")}
	assert.Equal(t, "Countess", named.DisplayName("ada@x.test", true))
	assert.Equal(t, "Ada Lovelace", named.DisplayName("ada@x.test", false), "the workspace does not use nicknames")
	assert.Equal(t, "ada@x.test", users.Names{NickName: new("Countess")}.DisplayName("ada@x.test", false))
	assert.Equal(t, "Ada", users.Names{FirstName: new("Ada"), NickName: new(" ")}.DisplayName("ada@x.test", true))
}
