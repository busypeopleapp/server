// Package useragent reads the browser and the operating system from a
// User-Agent header, to name a session or a trusted browser for a person
// ("Firefox on macOS"). It knows the common browsers and systems only:
// anything else gives empty names, never an error.
package useragent

import "strings"

// Info is what a user agent tells. Empty fields are unknown.
type Info struct {
	// Browser is the browser's name, as people know it ("Firefox").
	Browser string
	// OS is the operating system's name ("macOS").
	OS string
}

// edge is the name of Microsoft Edge, which has a token per platform.
const edge = "Edge"

// marker maps a token found in a user agent to a name.
type marker struct {
	token string
	name  string
}

// browsers are tried in order: Chromium-based browsers and the iOS
// variants say "Chrome" or "Safari" too, so they come first.
var browsers = []marker{
	{"Electron/", "Electron"},
	{"Edg/", edge},
	{"EdgA/", edge},
	{"EdgiOS/", edge},
	{"OPR/", "Opera"},
	{"OPiOS/", "Opera"},
	{"SamsungBrowser/", "Samsung Internet"},
	{"Vivaldi/", "Vivaldi"},
	{"YaBrowser/", "Yandex Browser"},
	{"FxiOS/", "Firefox"},
	{"Firefox/", "Firefox"},
	{"CriOS/", "Chrome"},
	{"Chromium/", "Chromium"},
	{"Chrome/", "Chrome"},
	{"Safari/", "Safari"},
}

// systems are tried in order: iOS says "like Mac OS X" and Android says
// "Linux", so they come first.
var systems = []marker{
	{"iPhone", "iOS"},
	{"iPod", "iOS"},
	{"iPad", "iPadOS"},
	{"Android", "Android"},
	{"Windows", "Windows"},
	{"CrOS", "ChromeOS"},
	{"Macintosh", "macOS"},
	{"Mac OS X", "macOS"},
	{"Linux", "Linux"},
}

// Parse reads a user agent.
func Parse(userAgent string) Info {
	return Info{
		Browser: find(userAgent, browsers),
		OS:      find(userAgent, systems),
	}
}

func find(userAgent string, markers []marker) string {
	for _, m := range markers {
		if strings.Contains(userAgent, m.token) {
			return m.name
		}
	}
	return ""
}
