package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"busypeople.tech/server/internal/pkg/licences"
)

const (
	swaggerDir          = "thirdparty/swagger"
	swaggerPackagesFile = "thirdparty/swagger-packages.json"
	passwordsDir        = "thirdparty/commonpasswords"
	shortcodesFile      = "internal/pkg/customemoji/standard_shortcodes.txt"
)

// shortcodesVersion is in the header of shortcodesFile.
var shortcodesVersion = regexp.MustCompile(`(?m)^# emojibase-data (\S+), `)

// SwaggerPackages is what the bundles of the Swagger UI embedded include,
// recorded by [UpdateSwaggerPackages].
type SwaggerPackages struct {
	// Version is the release of Swagger UI they were read from.
	Version  string             `json:"version"`
	Packages []licences.Licence `json:"packages"`
}

// Assets lists the third-party files embedded in the binaries, and what the
// bundles of Swagger UI include.
func Assets(root string, reviewed *Reviewed) ([]licences.Licence, error) {
	swagger, errSwagger := swaggerUI(root, reviewed)
	passwords, errPasswords := commonPasswords(root)
	shortcodes, errShortcodes := emojiShortcodes(root, reviewed)
	if err := errors.Join(errSwagger, errPasswords, errShortcodes); err != nil {
		return nil, err
	}
	return append(swagger, passwords, shortcodes), nil
}

func swaggerUI(root string, reviewed *Reviewed) ([]licences.Licence, error) {
	version, err := readText(root, swaggerDir, "VERSION")
	if err != nil {
		return nil, err
	}
	version = strings.TrimSpace(version)
	dir := filepath.Join(root, swaggerDir)
	text, err := join(dir, []string{filepath.Join(dir, "LICENSE"), filepath.Join(dir, "NOTICE")})
	if err != nil {
		return nil, err
	}
	list := []licences.Licence{{
		Name: "swagger-ui-dist", Version: version, Licence: "Apache-2.0",
		Source: "https://github.com/swagger-api/swagger-ui/tree/v" + version,
		Modification: "index.html loads its files from /swagger/ instead of relative paths, and " +
			"swagger-initializer.js loads the API specification of this server instead of the example one. " +
			"Source maps, ES module bundles and swagger-ui.js are left out.",
		Text: text,
	}}

	raw, err := readText(root, swaggerPackagesFile)
	if err != nil {
		return nil, err
	}
	var bundled SwaggerPackages
	if err = json.Unmarshal([]byte(raw), &bundled); err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", swaggerPackagesFile, err)
	}
	if bundled.Version != version {
		return nil, fmt.Errorf("%s is of Swagger UI %s, not %s: run ./scripts/update_swagger_ui --force",
			swaggerPackagesFile, bundled.Version, version)
	}
	for _, p := range bundled.Packages {
		if r, ok := reviewed.Get(p.Name, p.Version); ok {
			p.Licence, p.Text = r.Licence, r.Text
		}
		if p.Text != "" {
			p.Text = withSource(p.Licence, p.Text, p.Source)
		}
		list = append(list, p)
	}
	return list, nil
}

func commonPasswords(root string) (licences.Licence, error) {
	version, errVersion := readText(root, passwordsDir, "VERSION")
	text, errText := readText(root, passwordsDir, "LICENSE")
	version = strings.TrimSpace(version)
	return licences.Licence{
		Name:         "SecLists",
		Version:      version,
		Licence:      "MIT",
		Source:       "https://github.com/danielmiessler/SecLists/tree/" + version,
		Modification: "Only the list of the 10,000 most common passwords is included, in lowercase, without its empty line.",
		Text:         clean(text),
	}, errors.Join(errVersion, errText)
}

func emojiShortcodes(root string, reviewed *Reviewed) (licences.Licence, error) {
	raw, err := readText(root, shortcodesFile)
	if err != nil {
		return licences.Licence{}, err
	}
	found := shortcodesVersion.FindStringSubmatch(raw)
	if found == nil {
		return licences.Licence{}, fmt.Errorf("%s does not tell its version of emojibase-data", shortcodesFile)
	}
	out := licences.Licence{
		Name: "emojibase-data", Version: found[1], Source: npmSource("emojibase-data", found[1]),
		Modification: "Only the English shortcodes a custom emoji could have are included, as a sorted text file.",
	}
	r, ok := reviewed.Get(out.Name, out.Version)
	if ok { // Else Validate asks for it.
		out.Licence, out.Text = r.Licence, r.Text
	}
	return out, nil
}

func readText(parts ...string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		return "", fmt.Errorf("failed to read a third-party file: %w", err)
	}
	return string(raw), nil
}
