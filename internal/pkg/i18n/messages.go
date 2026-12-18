package i18n

import (
	//nolint:gosec // No security involved here
	"crypto/md5"
	"fmt"
	"strings"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Message represents a translated message.
type Message struct {
	Context              *string
	DBID                 *types.IDV7
	Domain               *string
	InstanceTranslations []string
	Locale               Locale
	Message              string
	MessagePlural        *string
	Translations         []string
}

// Hash returns a the hash of the message.
func (m *Message) Hash() string {
	return computeHash(m.Domain, m.Context, m.Message, m.MessagePlural)
}

func getDBMessageHash(dbMsg *repository.I18nMessage) string {
	var domain *string
	if dbMsg.Domain.Valid {
		domain = &dbMsg.Domain.String
	}
	var translationContext *string
	if dbMsg.Context.Valid {
		translationContext = &dbMsg.Context.String
	}
	var plural *string
	if dbMsg.MessagePlural.Valid {
		plural = &dbMsg.MessagePlural.String
	}
	return computeHash(domain, translationContext, dbMsg.Message, plural)
}

func computeHash(
	domain *string,
	translationContext *string,
	msgID string,
	msgIDPlural *string,
) string {
	domainHash := ""
	if domain != nil {
		domainHash = *domain
	}
	ctxHash := ""
	if translationContext != nil {
		ctxHash = *translationContext
	}
	pluralHash := ""
	if msgIDPlural != nil {
		pluralHash = *msgIDPlural
	}
	//nolint:gosec // No security involved here
	return fmt.Sprintf("%x", md5.Sum([]byte(
		strings.Join(
			[]string{
				domainHash,
				ctxHash,
				msgID,
				pluralHash,
			},
			"|||",
		),
	)))
}

func (l *locale) getMessage(
	domain *string,
	translationContext *string,
	msgID string,
	msgIDPlural *string,
) *Message {
	l.messagesMtx.RLock()
	defer l.messagesMtx.RUnlock()
	msg, ok := l.messages[computeHash(domain, translationContext, msgID, msgIDPlural)]
	if ok {
		return msg
	}
	return nil
}
