// Package locales contains translations for different languages.
package locales

import "embed"

// Data embed all locale files.
//
//go:embed *
var Data embed.FS
