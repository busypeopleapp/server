package i18n

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/leonelquinteros/gotext/plurals"

	"busypeople.tech/server/internal/pkg/db/repository"
)

var (
	// ErrNoSuchLocale is returned when a locale is not found.
	ErrNoSuchLocale = errors.New("no such locale")

	availableLocales = make(map[repository.Locale]Locale)
	availableMtx     = sync.RWMutex{}
)

// FieldAndValue represents a field and its value for error messages.
type FieldAndValue struct {
	// Field is the name of the field.
	Field string
	// Value is the value of the field as msgid.
	Value string
	// ValuePlural is the optional pluralized value of the field as msgid_plural.
	ValuePlural string
	// Count is the optional count of the value for pluralization.
	Count int
	// Args are the optional arguments to format the value.
	Args []any
	// Domain is the optional domain of the message.
	Domain string
}

// Locale represents a supported locale.
type Locale interface {
	// Load (re)loads the locale data from the database and embed po files.
	Load(context.Context, repository.TXQuerier, ...EmbeddedFS) error

	// Code returns the language code of the locale.
	Code() repository.Locale
	// Country returns the ISO 3166-1 country of the locale lowercased.
	Country() string
	// Flag returns the unicode flag of the locale.
	Flag() string
	// Name returns the name of the locale in american english.
	Name() string
	// Language returns the ISO 639-1 language of the locale lowercased.
	Language() string
	// LocalizedName returns the name of the locale localized.
	LocalizedName() string
	// PluralDefinition returns the gettext notation of the plural definitions (eg: "n>1").
	PluralDefinition() string
	// PluralForms returns the number of forms for pluralization.
	PluralForms() uint8
	// FormatDate formats a time using the given layout with translated month names.
	FormatDate(t time.Time, layout string) string
	// ShortDate returns the short date time format of the locale.
	ShortDate() string
	// ShortDateTime returns the short date time format of the locale.
	ShortDateTime() string
	// LongDate returns the long date time format of the locale.
	LongDate() string
	// LongDateTime returns the long date time format of the locale.
	LongDateTime() string

	// Get returns the translated string with printf format.
	Get(msgid string, vars ...any) string
	// GetC returns the translated string with printf format with a context.
	GetC(translationContext, msgid string, vars ...any) string
	// GetN returns the pluralized translated string with printf format.
	GetN(msgid, msgidPlural string, n int, vars ...any) string
	// GetD returns the pluralized translated string with printf format for a given domain.
	GetD(domain, msgid string, vars ...any) string
	// GetCN returns the pluralized translated string with printf format with a context.
	GetCN(translationContext, msgid, msgidPlural string, n int, vars ...any) string
	// GetDC returns the translated string with printf format with a context, for a given domain.
	GetDC(domain, translationContext, msgid string, vars ...any) string
	// GetDN returns the pluralized translated string with printf format for a given domain.
	GetDN(domain, msgid, msgidPlural string, n int, vars ...any) string
	// GetDCN returns the pluralized translated string with printf format with a context for a given domain.
	GetDCN(domain, translationContext, msgid, msgidPlural string, n int, vars ...any) string

	// GeneralError returns a standard "An error occurred".
	GeneralError() error
	// Errorf returns the translated error with printf format.
	Errorf(msgid string, vars ...any) error
	// ErrorfC returns the translated error with printf format with a context.
	ErrorfC(translationContext, msgid string, vars ...any) error
	// ErrorfN returns the pluralized translated error with printf format.
	ErrorfN(msgid, msgidPlural string, n int, vars ...any) error
	// ErrorfD returns the pluralized translated error with printf format for a given domain.
	ErrorfD(domain, msgid string, vars ...any) error
	// ErrorfCN returns the pluralized translated error with printf format with a context.
	ErrorfCN(translationContext, msgid, msgidPlural string, n int, vars ...any) error
	// ErrorfDC returns the translated string with error format with a context, for a given domain.
	ErrorfDC(domain, translationContext, msgid string, vars ...any) error
	// ErrorfDN returns the pluralized translated error with printf format for a given domain.
	ErrorfDN(domain, msgid, msgidPlural string, n int, vars ...any) error
	// ErrorfDCN returns the pluralized translated error with printf format with a context for a given domain.
	ErrorfDCN(domain, translationContext, msgid, msgidPlural string, n int, vars ...any) error
}

type locale struct {
	code             repository.Locale
	country          string
	flag             string
	language         string
	localizedName    string
	name             string
	pluralDefinition string
	pluralForms      uint8
	plurals          plurals.Expression
	shortDate        string
	shortDateTime    string
	longDate         string
	longDateTime     string

	// key is a hash generated by computeHash()
	messages    map[string]*Message
	messagesMtx sync.RWMutex
}

// NewLocale creates a new locale.
func NewLocale(
	code repository.Locale,
	name string,
	localizedName string,
	flag string,
	pluralForms uint8,
	pluralDefinition string,
	shortDate string,
	shortDateTime string,
	longDate string,
	longDateTime string,
) (Locale, error) {
	if !code.Valid() {
		return nil, ErrNoSuchLocale
	}
	maxParts := 2
	parts := strings.SplitN(string(code), "_", maxParts)
	expr, err := plurals.Compile(pluralDefinition)
	if err != nil {
		return nil, fmt.Errorf("invalid plural definition: %s: %w", pluralDefinition, err)
	}
	return &locale{
		code:             code,
		country:          parts[1],
		flag:             flag,
		language:         parts[0],
		localizedName:    localizedName,
		name:             name,
		pluralDefinition: pluralDefinition,
		pluralForms:      pluralForms,
		plurals:          expr,
		shortDate:        shortDate,
		shortDateTime:    shortDateTime,
		longDate:         longDate,
		longDateTime:     longDateTime,

		messagesMtx: sync.RWMutex{},
		messages:    make(map[string]*Message),
	}, nil
}

// Get retrieves a locale by its code.
func Get(code repository.Locale) (Locale, error) {
	if !code.Valid() {
		return nil, ErrNoSuchLocale
	}
	availableMtx.RLock()
	defer availableMtx.RUnlock()
	for c, v := range availableLocales {
		if c == code {
			return v, nil
		}
	}
	return nil, ErrNoSuchLocale
}

// All retrieves all available locales.
func All() []Locale {
	list := make([]Locale, len(availableLocales))
	availableMtx.RLock()
	defer availableMtx.RUnlock()
	i := 0
	for _, v := range availableLocales {
		list[i] = v
		i++
	}
	return list
}

// Code returns the language code of the locale.
func (l *locale) Code() repository.Locale {
	return l.code
}

// Country returns the ISO 3166-1 country of the locale lowercased.
func (l *locale) Country() string {
	return l.country
}

// Flag returns the unicode flag of the locale.
func (l *locale) Flag() string {
	return l.flag
}

// PluralForms returns the number of forms for pluralization.
func (l *locale) PluralForms() uint8 {
	return l.pluralForms
}

// Name returns the name of the locale in american english.
func (l *locale) Name() string {
	return l.name
}

// Language returns the ISO 639-1 language of the locale lowercased.
func (l *locale) Language() string {
	return l.language
}

// LocalizedName returns the name of the locale localized.
func (l *locale) LocalizedName() string {
	return l.localizedName
}

// PluralDefinition returns the gettext notation of the plural definitions (eg: "n>1").
func (l *locale) PluralDefinition() string {
	return l.pluralDefinition
}

// FormatDate formats a time using the locale's long date-time layout with translated month names.
func (l *locale) FormatDate(t time.Time, layout string) string {
	formatted := t.Format(layout)
	englishMonth := t.Month().String()
	translatedMonth := l.GetC("month", englishMonth)
	return strings.Replace(formatted, englishMonth, translatedMonth, 1)
}

// ShortDate returns the short date time format of the locale.
func (l *locale) ShortDate() string {
	return l.shortDate
}

// ShortDateTime returns the short date time format of the locale.
func (l *locale) ShortDateTime() string {
	return l.shortDateTime
}

// LongDate returns the long date time format of the locale.
func (l *locale) LongDate() string {
	return l.longDate
}

// LongDateTime returns the long date time format of the locale.
func (l *locale) LongDateTime() string {
	return l.longDateTime
}

func init() {
	// Month names for FormatDate — must match time.Month.String() values.
	DefaultLocale.GetC("month", "January")
	DefaultLocale.GetC("month", "February")
	DefaultLocale.GetC("month", "March")
	DefaultLocale.GetC("month", "April")
	DefaultLocale.GetC("month", "May")
	DefaultLocale.GetC("month", "June")
	DefaultLocale.GetC("month", "July")
	DefaultLocale.GetC("month", "August")
	DefaultLocale.GetC("month", "September")
	DefaultLocale.GetC("month", "October")
	DefaultLocale.GetC("month", "November")
	DefaultLocale.GetC("month", "December")
}
