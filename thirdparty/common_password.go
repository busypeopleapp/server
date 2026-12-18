package thirdparty

import (
	"bytes"
	"embed"
	"fmt"
	"strings"
)

// CommonPassword holds the list of the 10000 most common, lowercased.
// From https://github.com/danielmiessler/SecLists/blob/master/Passwords/Common-Credentials/xato-net-10-million-passwords-10000.txt.
//
//go:embed commonpasswords/list.txt
var commonPasswordsSource embed.FS

var commonPasswords map[string]struct{}

// IsCommonPassword checks if a password is in the common passwords list.
func IsCommonPassword(password string) bool {
	_, ok := commonPasswords[strings.ToLower(password)]
	return ok
}

func init() {
	commonPasswords = make(map[string]struct{})
	f, err := commonPasswordsSource.ReadFile("commonpasswords/list.txt")
	if err != nil {
		panic(fmt.Errorf("failed to read embed common passwords: %w", err))
	}
	for line := range bytes.SplitSeq(f, []byte{'\n'}) {
		commonPasswords[strings.ToLower(strings.TrimSpace(string(line)))] = struct{}{}
	}
}
