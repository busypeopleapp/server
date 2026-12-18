package mailing

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"

	"github.com/wneessen/go-mail"
	gomailLog "github.com/wneessen/go-mail/log"
	"go.uber.org/zap"
)

func (i *Instance) resetClient(ctx context.Context) error {
	i.mailerMtx.Lock()
	defer i.mailerMtx.Unlock()

	i.client = nil
	// A new configuration: the last connection's outcome no longer tells.
	i.recordDial(nil)

	if !i.Enabled(ctx) {
		return nil
	}

	client, err := i.buildClient(ctx)
	if err != nil {
		return err
	}
	i.client = client
	return nil
}

func (i *Instance) buildClient(ctx context.Context) (*mail.Client, error) {
	hostname, err := i.settings.GetString(ctx, settingsCategory, settingsSMTPAddress)
	if err != nil {
		return nil, fmt.Errorf("failed to get smtp server address: %w", err)
	}
	if hostname == "" {
		return nil, errors.New("smtp server address is empty")
	}

	port, err := i.settings.GetUint16(ctx, settingsCategory, settingsSMTPPort)
	if err != nil {
		return nil, fmt.Errorf("failed to get smtp server port: %w", err)
	}
	opts := []mail.Option{
		mail.WithPort(int(port)),
		mail.WithSMTPAuth(mail.SMTPAuthAutoDiscover),
		mail.WithLogger(newMailLogger(i.logger)),
	}

	debug, err := i.settings.GetBool(ctx, settingsCategory, settingsSMTPDebug)
	if err != nil {
		return nil, fmt.Errorf("failed to get smtp debug setting: %w", err)
	}
	if debug {
		opts = append(opts, mail.WithDebugLog())
	}

	user, err := i.settings.GetString(ctx, settingsCategory, settingsSMTPUser)
	if err != nil {
		return nil, fmt.Errorf("failed to get smtp server user: %w", err)
	}
	if user != "" {
		opts = append(opts, mail.WithUsername(user))
	}

	password, err := i.settings.GetString(ctx, settingsCategory, settingsSMTPPassword)
	if err != nil {
		return nil, fmt.Errorf("failed to get smtp server password: %w", err)
	}
	if password != "" {
		opts = append(opts, mail.WithPassword(password))
	}

	localName, err := i.settings.GetString(ctx, settingsCategory, settingsSMTPLocalname)
	if err != nil {
		return nil, fmt.Errorf("failed to get smtp local name: %w", err)
	}
	if password != "" {
		opts = append(opts, mail.WithHELO(localName))
	}

	noVerify, err := i.settings.GetBool(ctx, settingsCategory, settingsSMTPSSLNoVerify)
	if err != nil {
		return nil, fmt.Errorf("failed to get smtp ssl no verify setting: %w", err)
	}
	if noVerify {
		//nolint:gosec // it's explicitly set by the user
		opts = append(opts, mail.WithTLSConfig(&tls.Config{InsecureSkipVerify: true}))
	}

	ssl, err := i.settings.GetBool(ctx, settingsCategory, settingsSMTPSSL)
	if err != nil {
		return nil, fmt.Errorf("failed to get smtp ssl setting: %w", err)
	}
	if ssl {
		opts = append(opts, mail.WithSSL())
	}

	client, err := mail.NewClient(hostname, opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create mail client: %w", err)
	}

	return client, nil
}

type mailLogger struct {
	logger *zap.Logger
}

func newMailLogger(logger *zap.Logger) *mailLogger {
	return &mailLogger{
		logger: logger.With(zap.String("package", "wneessen/go-mail")),
	}
}

func (l *mailLogger) Debugf(entry gomailLog.Log) {
	l.logger.Debug(
		entry.Format,
		zap.String("direction", directionToString(entry.Direction)),
		zap.Any("message", entry.Messages),
	)
}

func (l *mailLogger) Infof(entry gomailLog.Log) {
	l.logger.Info(
		entry.Format,
		zap.String("direction", directionToString(entry.Direction)),
		zap.Any("message", entry.Messages),
	)
}

func (l *mailLogger) Warnf(entry gomailLog.Log) {
	l.logger.Warn(
		entry.Format,
		zap.String("direction", directionToString(entry.Direction)),
		zap.Any("message", entry.Messages),
	)
}

func (l *mailLogger) Errorf(entry gomailLog.Log) {
	l.logger.Error(
		entry.Format,
		zap.String("direction", directionToString(entry.Direction)),
		zap.Any("message", entry.Messages),
	)
}

func directionToString(dir gomailLog.Direction) string {
	if dir == gomailLog.DirClientToServer {
		return "to"
	}
	return "from"
}
