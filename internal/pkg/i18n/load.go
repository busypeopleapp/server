package i18n

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/gosimple/slug"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	po "busypeople.tech/server/locales"
)

// EmbeddedFS is the interface for embedded locales po files.
type EmbeddedFS interface {
	// ReadDir reads and returns the entire named directory.
	ReadDir(string) ([]EmbeddedDirEntry, error)
	// GetReader opens the named file for reading and returns it as an [fs.File].
	// The returned file implements io.Seeker and io.ReaderAt when the file is not a directory.
	Open(string) (EmbeddedFile, error)
}

// EmbeddedDirEntry is the interface for embedded directory entries.
type EmbeddedDirEntry interface {
	// Name returns the name of the entry.
	Name() string
}

// EmbeddedFile is the interface for embedded files.
type EmbeddedFile interface {
	io.ReadCloser
}

func (i *I) load(ctx context.Context, codes ...repository.Locale) error {
	if len(codes) == 0 {
		codes = repository.AllLocaleValues()
	}
	for _, code := range codes {
		l, err := Get(code)
		if err != nil {
			return err
		}
		if err = l.Load(ctx, i.db.Read().GetRepository()); err != nil {
			return fmt.Errorf("failed to load locale %q: %w", string(code), err)
		}
		i.logger.With(zap.String("locale", string(code))).Info("(re)loaded locale")
	}
	return nil
}

// Load loads a locale using from embed sources and from database.
// If q is nil, database translations are not loaded.
func (l *locale) Load(ctx context.Context, q repository.TXQuerier, specificEmbedFS ...EmbeddedFS) error {
	var source EmbeddedFS
	if len(specificEmbedFS) > 0 {
		source = specificEmbedFS[0]
	} else {
		source = &embedFS{po.Data}
	}
	l.messagesMtx.Lock()
	defer l.messagesMtx.Unlock()

	files, err := source.ReadDir(string(l.code))
	if err != nil {
		return fmt.Errorf("failed to list embed po files: %w", err)
	}

	for _, file := range files {
		if errLoad := l.loadFile(file, source); errLoad != nil {
			return errLoad
		}
	}

	if q != nil {
		return l.loadDB(ctx, q)
	}
	return nil
}

func (l *locale) loadFile(file EmbeddedDirEntry, source EmbeddedFS) error {
	filePath := path.Join(string(l.code), file.Name())
	if !strings.HasSuffix(file.Name(), ".po") {
		return nil
	}
	f, err := source.Open(filePath)
	if err != nil {
		return fmt.Errorf("%s: failed open embed file: %w", filePath, err)
	}
	defer f.Close()

	po, err := ParsePOFile(f)
	if err != nil {
		return fmt.Errorf("failed to parse embed file %s: %w", filePath, err)
	}
	v, ok := po.Header.Get("X-BusyPeople-Domain")
	if !ok || len(v.GetValues()) == 0 {
		return fmt.Errorf("%s: file has no X-BusyPeople-Domain", filePath)
	}
	var domain *string
	if v.GetValues()[0] != "default" {
		domain = &v.GetValues()[0]
	}
	for _, msg := range po.Messages {
		var translationContext *string
		if msg.MsgContext != "" {
			translationContext = &msg.MsgContext
		}
		var plural *string
		if msg.MsgIDPlural != "" {
			plural = &msg.MsgIDPlural
		}
		msg2 := &Message{
			Context:       translationContext,
			Domain:        domain,
			Locale:        l,
			Message:       msg.MsgID,
			MessagePlural: plural,
			Translations:  msg.MsgStr,
		}
		l.messages[msg2.Hash()] = msg2
	}
	return nil
}

func (l *locale) loadDB(ctx context.Context, q repository.TXQuerier) error {
	msgs, err := q.SelectAllForLocale(ctx, l.code)
	if err != nil && !db.IsErrNotFound(err) {
		return err
	}
	for _, msg := range msgs {
		hash := getDBMessageHash(msg)
		existing, ok := l.messages[hash]
		if !ok {
			var domain *string
			if msg.Domain.Valid {
				domain = &msg.Domain.String
			}
			var translationContext *string
			if msg.Context.Valid {
				translationContext = &msg.Context.String
			}
			var plural *string
			if msg.MessagePlural.Valid {
				plural = &msg.MessagePlural.String
			}
			existing = &Message{
				Context:       translationContext,
				Domain:        domain,
				Locale:        l,
				Message:       msg.Message,
				MessagePlural: plural,
			}
		}
		existing.InstanceTranslations = msg.Translations
		existing.DBID = &msg.ID
		l.messages[hash] = existing
	}
	return nil
}

// GetPOFileForDomain returns the file name for a given domain.
func GetPOFileForDomain(domain string) (string, error) {
	if domain == "" {
		return "", errors.New("empty domain")
	}
	return strings.ReplaceAll(
		fmt.Sprintf(
			"%s.po",
			slug.Make(domain),
		),
		"-",
		"_",
	), nil
}

type embedFS struct {
	data embed.FS
}

// ReadDir reads and returns the entire named directory.
func (efs *embedFS) ReadDir(path string) ([]EmbeddedDirEntry, error) {
	entries, err := efs.data.ReadDir(path)
	if err != nil {
		return nil, err
	}
	res := make([]EmbeddedDirEntry, len(entries))
	for i, entry := range entries {
		res[i] = entry
	}
	return res, nil
}

// GetReader opens the named file for reading and returns it as an [fs.File].
// The returned file implements [io.Seeker] and [io.ReaderAt] when the file is not a directory.
func (efs *embedFS) Open(path string) (EmbeddedFile, error) {
	f, err := efs.data.Open(path)
	if err != nil {
		return nil, err
	}
	return f, nil
}
