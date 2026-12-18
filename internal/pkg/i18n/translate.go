package i18n

import (
	"fmt"
)

// Get returns the translated string with printf format.
func (l *locale) Get(msgid string, vars ...any) string {
	return l.formatMessage(nil, nil, msgid, nil, 1, vars...)
}

// GetC returns the translated string with printf format with a context.
func (l *locale) GetC(translationContext, msgid string, vars ...any) string {
	return l.formatMessage(nil, &translationContext, msgid, nil, 1, vars...)
}

// GetN returns the pluralized translated string with printf format.
func (l *locale) GetN(msgid, msgidPlural string, n int, vars ...any) string {
	return l.formatMessage(nil, nil, msgid, &msgidPlural, n, vars...)
}

// GetD returns the pluralized translated string with printf format for a given domain.
func (l *locale) GetD(domain, msgid string, vars ...any) string {
	return l.formatMessage(&domain, nil, msgid, nil, 1, vars...)
}

// GetCN returns the pluralized translated string with printf format with a context.
func (l *locale) GetCN(translationContext string, msgid string, msgidPlural string, n int, vars ...any) string {
	return l.formatMessage(nil, &translationContext, msgid, &msgidPlural, n, vars...)
}

// GetDC returns the translated string with printf format with a context, for a given domain.
func (l *locale) GetDC(domain, translationContext, msgid string, vars ...any) string {
	return l.formatMessage(&domain, &translationContext, msgid, nil, 1, vars...)
}

// GetDN returns the pluralized translated string with printf format for a given domain.
func (l *locale) GetDN(domain, msgid, msgidPlural string, n int, vars ...any) string {
	return l.formatMessage(&domain, nil, msgid, &msgidPlural, n, vars...)
}

// GetDCN returns the pluralized translated string with printf format with a context for a given domain.
func (l *locale) GetDCN(domain, translationContext, msgid, msgidPlural string, n int, vars ...any) string {
	return l.formatMessage(&domain, &translationContext, msgid, &msgidPlural, n, vars...)
}

// GeneralError returns a standard "An error occurred".
func (l *locale) GeneralError() error {
	_ = l.GetC(
		"General error message",
		"An error occurred, please try again later",
	)
	return l.formatError(
		nil,
		new("General error message"),
		"An error occurred, please try again later",
		nil, 1, nil)
}

// Errorf returns the translated error with printf format.
func (l *locale) Errorf(msgid string, vars ...any) error {
	return l.formatError(nil, nil, msgid, nil, 1, vars...)
}

// ErrorfC returns the translated error with printf format with a context.
func (l *locale) ErrorfC(translationContext, msgid string, vars ...any) error {
	return l.formatError(nil, &translationContext, msgid, nil, 1, vars...)
}

// ErrorfN returns the pluralized translated error with printf format.
func (l *locale) ErrorfN(msgid, msgidPlural string, n int, vars ...any) error {
	return l.formatError(nil, nil, msgid, &msgidPlural, n, vars...)
}

// ErrorfD returns the pluralized translated error with printf format for a given domain.
func (l *locale) ErrorfD(domain, msgid string, vars ...any) error {
	return l.formatError(&domain, nil, msgid, nil, 1, vars...)
}

// ErrorfCN returns the pluralized translated error with printf format with a context.
func (l *locale) ErrorfCN(translationContext, msgid, msgidPlural string, n int, vars ...any) error {
	return l.formatError(nil, &translationContext, msgid, &msgidPlural, n, vars...)
}

// ErrorfDC returns the translated string with error format with a context, for a given domain.
func (l *locale) ErrorfDC(domain, translationContext, msgid string, vars ...any) error {
	return l.formatError(&domain, &translationContext, msgid, nil, 1, vars...)
}

// ErrorfDN returns the pluralized translated error with printf format for a given domain.
func (l *locale) ErrorfDN(domain, msgid, msgidPlural string, n int, vars ...any) error {
	return l.formatError(&domain, nil, msgid, &msgidPlural, n, vars...)
}

// ErrorfDCN returns the pluralized translated error with printf format with a context for a given domain.
func (l *locale) ErrorfDCN(domain, translationContext, msgid, msgidPlural string, n int, vars ...any) error {
	return l.formatError(&domain, &translationContext, msgid, &msgidPlural, n, vars...)
}

func (l *locale) formatMessage(
	domain *string,
	translationContext *string,
	msgID string,
	msgIDPlural *string,
	n int,
	vars ...any,
) string {
	msg := l.getMessage(domain, translationContext, msgID, msgIDPlural)
	var def []string
	var instance []string
	if msg != nil {
		def = msg.Translations
		instance = msg.InstanceTranslations
	}
	return fmt.Sprintf(l.pickTranslation(msgID, msgIDPlural, n, def, instance), vars...)
}
func (l *locale) formatError(
	domain *string,
	translationContext *string,
	msgID string,
	msgIDPlural *string,
	n int,
	vars ...any,
) error {
	msg := l.getMessage(domain, translationContext, msgID, msgIDPlural)
	var def []string
	var instance []string
	if msg != nil {
		def = msg.Translations
		instance = msg.InstanceTranslations
	}
	return fmt.Errorf(l.pickTranslation(msgID, msgIDPlural, n, def, instance), vars...)
}

func (l *locale) pickTranslation(msgID string, msgIDPlural *string, n int, def, instance []string) string {
	idx := 0
	if msgIDPlural != nil {
		idx = max(l.plurals.Eval(uint32(n)), 0)
	}
	if len(instance) > idx && instance[idx] != "" {
		return instance[idx]
	}
	if len(def) > idx && def[idx] != "" {
		return def[idx]
	}
	// Untranslated: the source texts follow the locale's plural rule (for
	// English, the singular for 1 only).
	if msgIDPlural != nil && idx > 0 {
		return *msgIDPlural
	}
	return msgID
}
