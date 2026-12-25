package mailing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/wneessen/go-mail"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/metrics"
	"busypeople.tech/server/pkg/types"
)

// BotEmailDomain is the made-up domain of the integrations' bots: the
// outbox never sends to it.
const BotEmailDomain = "bots.invalid"

// SeedUserEmailDomainPrefix marks recipient addresses synthesized by
// `cmd/seed` (e.g. `seed-19444-esbsmu@seeduserdonotsendmail-foo.net`).
// The outbox skips the SMTP send for these and treats the row as sent
// — see [Instance.handleOutboxEmail].
const SeedUserEmailDomainPrefix = "seeduserdonotsendmail-"

// NewMail adds a new mail to outbox.
func (i *Instance) NewMail(ctx context.Context, msg *Message, tx ...pgx.Tx) (types.IDV7, error) {
	if !i.Enabled(ctx) {
		return types.IDV7{}, errors.New("mailing is disabled")
	}

	if err := msg.validate(); err != nil {
		return types.IDV7{}, fmt.Errorf("invalid message: %w", err)
	}

	params := &repository.InsertMailParams{
		Workspace: msg.Workspace,
		Subject:   msg.Subject,
		Data:      msg.dataBytes,
		ExpiresAt: msg.Expiration,
		Address:   db.NullString(msg.Address),
	}
	if msg.Address == "" {
		params.Recipient = types.NewNullIDV7FromIDV7(&msg.Recipient)
	}
	ent, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).InsertMail(ctx, params)
	if err != nil {
		return types.IDV7{}, fmt.Errorf("failed to create mail: %w", err)
	}
	template := msg.Template
	if template == "" {
		template = "other"
	}
	MailsQueuedTotal.Inc(template)
	return ent.ID, nil
}

// ApplySettings gives a mail about to be sent what the instance's settings
// decide: its legal text, and whether it keeps its help link. A change of
// them applies to the mails already queued too.
func (i *Instance) ApplySettings(ctx context.Context, data *MessageData) error {
	legalText, err := i.settings.GetString(ctx, settingsCategory, settingsLegalText)
	if err != nil {
		return fmt.Errorf("failed to get legal text setting: %w", err)
	}
	data.LegalText = strings.TrimSpace(legalText)

	helpLinks, err := i.settings.GetBool(ctx, settingsCategory, settingsHelpLinks)
	if err != nil {
		return fmt.Errorf("failed to get help links setting: %w", err)
	}
	if !helpLinks {
		data.Help = nil
	}
	return nil
}

func (i *Instance) createMailObj(ctx context.Context, mailObj *repository.Mail, tx ...pgx.Tx) (*mail.Msg, error) {
	to, err := i.recipientAddress(ctx, mailObj)
	if err != nil {
		return nil, err
	}

	slug := ""
	if mailObj.Workspace.Valid {
		ws, wsErr := i.workspaces.Get(ctx, mailObj.Workspace.IDV7, tx...)
		if wsErr != nil {
			return nil, fmt.Errorf("failed to get workspace: %w", wsErr)
		}
		slug = ws.Slug()
	}

	var data *MessageData
	err = json.Unmarshal(mailObj.Data, &data)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal mail data: %w", err)
	}
	err = data.prepare(ctx, i.settings, slug)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare mail data: %w", err)
	}

	if err = i.ApplySettings(ctx, data); err != nil {
		return nil, err
	}

	fromAddr, err := i.settings.GetString(ctx, settingsCategory, settingsFromAddress)
	if err != nil {
		return nil, fmt.Errorf("failed to get from address setting: %w", err)
	}
	fromName, err := i.settings.GetString(ctx, settingsCategory, settingsFromName)
	if err != nil {
		return nil, fmt.Errorf("failed to get from name setting: %w", err)
	}
	return Compose(Envelope{
		ID:          getMessageID(mailObj),
		FromName:    fromName,
		FromAddress: fromAddr,
		To:          to,
		Subject:     mailObj.Subject,
	}, data)
}

// recipientAddress is where a mail goes: its user's address, or the one it
// was queued for.
func (i *Instance) recipientAddress(ctx context.Context, mailObj *repository.Mail) (string, error) {
	if mailObj.Address.Valid {
		return mailObj.Address.String, nil
	}
	usr, err := i.users.Get(ctx, mailObj.Recipient.IDV7)
	if err != nil {
		return "", fmt.Errorf("failed to get user: %w", err)
	}
	return usr.Email(), nil
}

func (i *Instance) start(ctx context.Context) {
	i.mailerMtx.Lock()
	defer i.mailerMtx.Unlock()

	if i.outboxTicker != nil {
		i.outboxTicker.Stop()
	}
	i.outboxTicker = nil

	i.outboxTicker = time.NewTicker(10 * time.Second)

	go func() {
		for {
			select {
			case <-i.stopCh:
				return
			case <-i.outboxTicker.C:
				i.checkOutbox(ctx)
			}
		}
	}()
}

func (i *Instance) stop(ctx context.Context) {
	i.mailerMtx.Lock()
	defer i.mailerMtx.Unlock()

	if i.outboxTicker != nil {
		i.outboxTicker.Stop()
	}
	go func() {
		select {
		case <-ctx.Done():
			return
		case i.stopCh <- true:
			return
		}
	}()
}

func (i *Instance) checkOutbox(ctx context.Context) {
	logger := i.logger.With(zap.String("action", "checkOutbox"))

	volume, err := i.settings.GetInt32(ctx, settingsCategory, settingsOutboxVolume)
	if err != nil {
		logger.Error("failed to get outbox volume setting", zap.Error(err))
		return
	}
	maxRetries, err := i.settings.GetUint8(ctx, settingsCategory, settingsOutboxMaxRetries)
	if err != nil {
		logger.Error("failed to get outbox retry setting", zap.Error(err))
		return
	}

	if errPurge := i.db.Write().GetRepository().DeleteExpiredMailsToAddresses(ctx); errPurge != nil {
		logger.Warn("failed to delete the expired mails to addresses", zap.Error(errPurge))
	}

	tx, err := i.db.Write().GetConn().Begin(ctx)
	if err != nil {
		logger.Error("failed to start transaction", zap.Error(err))
		return
	}
	q := i.db.Write().GetRepository().WithTx(tx)

	defer func() {
		if err != nil {
			if rbErr := tx.Rollback(ctx); rbErr != nil {
				logger.Error("failed to rollback transaction", zap.Error(rbErr))
			}
			return
		}
		if cmErr := tx.Commit(ctx); cmErr != nil {
			logger.Error("failed to commit transaction", zap.Error(cmErr))
			return
		}
	}()

	var ents []*repository.Mail
	ents, err = q.SelectMailsToSend(ctx, volume)
	if err != nil {
		return
	}
	if len(ents) == 0 {
		return
	}

	i.mailerMtx.RLock()
	defer i.mailerMtx.RUnlock()

	if i.client == nil {
		err = errors.New("no mailer client available")
		logger.Error("mailer client not initialized")
		return
	}
	err = i.client.DialWithContext(ctx)
	i.recordDial(err)
	if err != nil {
		MailsDialFailuresTotal.Inc()
		logger.Error("failed to dial mailer client", zap.Error(err))
		return
	}

	for _, ent := range ents {
		i.handleOutboxEmail(ctx, i.client, ent, maxRetries, tx)
	}
	if errClose := i.client.Close(); errClose != nil {
		logger.Error("failed to close mailer client", zap.Error(errClose))
	}
	if len(ents) > 0 {
		logger.Debug("processed outbox emails", zap.Int("count", len(ents)))
	}
}

func (i *Instance) handleOutboxEmail(
	ctx context.Context,
	client *mail.Client,
	ent *repository.Mail,
	maxRetries uint8,
	tx pgx.Tx,
) {
	logger := i.logger.With(
		zap.String("action", "handleOutboxEmail"),
		zap.String("mail_id", ent.ID.String()),
	)
	q := i.db.Write().GetRepository().WithTx(tx)
	var err error
	skipped := false

	defer func() {
		var errUpdate error
		done := false
		if err != nil {
			if ent.Retries < int16(maxRetries) {
				MailsSentTotal.Inc("retried")
				errUpdate = q.UpdateMailRetry(ctx, ent.ID)
			} else {
				MailsSentTotal.Inc("failed")
				errUpdate = q.UpdateMailFatal(ctx, ent.ID)
				done = true
			}
		} else {
			MailsSentTotal.Inc(sentResult(skipped))
			errUpdate = q.UpdateMailSent(ctx, ent.ID)
			done = true
		}
		// Nothing is kept of a mail to someone without an account.
		if errUpdate == nil && done && ent.Address.Valid {
			errUpdate = q.DeleteMailToAddress(ctx, ent.ID)
		}
		if errUpdate != nil {
			logger.Error("failed to update mail status", zap.Error(errUpdate))
		}
	}()

	var msg *mail.Msg
	msg, err = i.createMailObj(ctx, ent, tx)
	if err != nil {
		logger.Error("failed to create mail object", zap.Error(err))
		return
	}

	// Bots have made-up .invalid addresses, never read. Seeded users
	// (cmd/seed) get fake addresses on a dedicated domain
	// prefix that we control — there is no real MX behind it. Sending
	// to them would either bounce or, worse, hit a real third-party
	// domain after a typo. Skip the SMTP round-trip and let the deferred
	// status update mark the row as sent.
	if recipients := msg.GetToString(); len(recipients) > 0 && isSeedUserEmail(recipients[0]) {
		logger.Debug("skipping send for seed user recipient", zap.String("recipient", recipients[0]))
		skipped = true
		return
	}

	start := time.Now()
	if err = client.Send(msg); err != nil {
		logger.Error("failed to send mail", zap.Error(err))
	}
	MailsSendDurationSeconds.Since(start)
}

// sentResult is the result of a mail marked sent: skipped when no SMTP
// server saw it (a seeded user's address).
func sentResult(skipped bool) string {
	if skipped {
		return "skipped"
	}
	return "sent"
}

// isSeedUserEmail tells an address nobody reads: a seeded user's, or a
// bot's.
func isSeedUserEmail(email string) bool {
	at := strings.IndexByte(email, '@')
	if at < 0 || at == len(email)-1 {
		return false
	}
	domain := email[at+1:]
	return strings.HasPrefix(domain, SeedUserEmailDomainPrefix) || strings.EqualFold(domain, BotEmailDomain)
}

func getMessageID(mail *repository.Mail) string {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "localhost.localdomain"
	}
	return fmt.Sprintf("%s@%s", mail.ID.String(), hostname)
}

// startMetrics sets how the gauges of the mail outbox are read: both read
// the same backlog, once a second at most.
func (i *Instance) startMetrics() {
	backlog := metrics.NewCache(
		"the mail backlog",
		i.logger,
		func(ctx context.Context) (*repository.SelectMailsBacklogRow, error) {
			return i.db.Read().GetRepository().SelectMailsBacklog(ctx)
		},
	)
	MailsPending.Use(func() float64 {
		if b := backlog.Get(); b != nil {
			return float64(b.Pending)
		}
		return 0
	})
	MailsOldestPendingSeconds.Use(func() float64 {
		if b := backlog.Get(); b != nil {
			return b.OldestSeconds
		}
		return 0
	})
	MailsExpiredLastHour.Use(func() float64 {
		if b := backlog.Get(); b != nil {
			return float64(b.ExpiredLastHour)
		}
		return 0
	})
}
