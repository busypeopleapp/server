package integration

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// ErrNoInstallation is an installation a [Store] does not hold.
var ErrNoInstallation = errors.New("no such installation")

// Installation is an integration added to a workspace, with the
// credentials its setup exchange gave. One integration service may serve
// any number of installations, on any number of servers.
type Installation struct {
	// ID is the installation's id: its OAuth client_id.
	ID string `json:"installation_id"`
	// ClientSecret, with ID, gets access tokens at TokenURL.
	ClientSecret string `json:"client_secret"`
	// SigningSecret signs the webhooks sent to the installation.
	SigningSecret string `json:"signing_secret"`
	// TokenURL is the workspace's OAuth token endpoint.
	TokenURL string `json:"token_url"`
	// APIURL is where the REST API is reached, without a trailing slash.
	APIURL        string `json:"api_url"`
	WorkspaceID   string `json:"workspace_id"`
	WorkspaceSlug string `json:"workspace_slug"`
	// WebURL is the workspace's web app, without a trailing slash, for
	// links to it ([Client.PageURL]): the origin of the setup's return
	// URL. Empty for an installation set up without one, or by an SDK
	// that did not keep it.
	WebURL string `json:"web_url,omitempty"`
	// BotID is the user id of the installation's bot.
	BotID string `json:"bot_id"`
	// Scopes and Events are what the installation holds.
	Scopes []Scope     `json:"scopes"`
	Events []EventType `json:"events"`
}

// Store keeps the installations' credentials. It must be safe for
// concurrent use, and should keep them encrypted at rest when it writes
// them anywhere: they let anyone act as the bot.
type Store interface {
	// Save adds or replaces an installation, by its ID.
	Save(ctx context.Context, in Installation) error
	// Get reads an installation: [ErrNoInstallation] when there is none.
	Get(ctx context.Context, id string) (Installation, error)
	// Delete removes an installation; none is no error.
	Delete(ctx context.Context, id string) error
	// List gives every installation.
	List(ctx context.Context) ([]Installation, error)
}

// CursorStore is a [Store] that also keeps, per installation, the id of
// the last event handled, so that [Bot.Stream] catches up from it after
// a restart. Without it, the stream catches up within the process only.
type CursorStore interface {
	Store
	// LastEventID is the last event handled; empty when none.
	LastEventID(ctx context.Context, installation string) (string, error)
	// SetLastEventID keeps the last event handled.
	SetLastEventID(ctx context.Context, installation, eventID string) error
}

// MemoryStore is a [CursorStore] in memory: everything is lost when the
// process stops. Its zero value is ready to use.
type MemoryStore struct {
	mtx           sync.RWMutex
	installations map[string]Installation
	cursors       map[string]string
}

// NewMemoryStore creates an empty store in memory.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{}
}

// Save adds or replaces an installation.
func (s *MemoryStore) Save(_ context.Context, in Installation) error {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if s.installations == nil {
		s.installations = map[string]Installation{}
	}
	s.installations[in.ID] = in
	return nil
}

// Get reads an installation.
func (s *MemoryStore) Get(_ context.Context, id string) (Installation, error) {
	s.mtx.RLock()
	defer s.mtx.RUnlock()
	in, ok := s.installations[id]
	if !ok {
		return Installation{}, ErrNoInstallation
	}
	return in, nil
}

// Delete removes an installation and its cursor.
func (s *MemoryStore) Delete(_ context.Context, id string) error {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	delete(s.installations, id)
	delete(s.cursors, id)
	return nil
}

// List gives every installation, by id.
func (s *MemoryStore) List(_ context.Context) ([]Installation, error) {
	s.mtx.RLock()
	defer s.mtx.RUnlock()
	out := make([]Installation, 0, len(s.installations))
	for _, in := range s.installations {
		out = append(out, in)
	}
	slices.SortFunc(out, func(a, b Installation) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

// LastEventID is the last event handled for an installation.
func (s *MemoryStore) LastEventID(_ context.Context, installation string) (string, error) {
	s.mtx.RLock()
	defer s.mtx.RUnlock()
	return s.cursors[installation], nil
}

// SetLastEventID keeps the last event handled for an installation.
func (s *MemoryStore) SetLastEventID(_ context.Context, installation, eventID string) error {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if s.cursors == nil {
		s.cursors = map[string]string{}
	}
	s.cursors[installation] = eventID
	return nil
}

// FileStorage is a [CursorStore] in a JSON file, written with mode
// 0600 and replaced atomically on each change. It suits a single process
// with a few installations; it does not encrypt the secrets.
type FileStorage struct {
	path string
	mtx  sync.Mutex
}

// FileStore is a [CursorStore] in the JSON file at path, created on the
// first save.
func FileStore(path string) *FileStorage {
	return &FileStorage{path: path}
}

// Save adds or replaces an installation.
func (s *FileStorage) Save(_ context.Context, in Installation) error {
	return s.update(func(f *storeFile) { f.Installations[in.ID] = in })
}

// Get reads an installation.
func (s *FileStorage) Get(_ context.Context, id string) (Installation, error) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	f, err := s.read()
	if err != nil {
		return Installation{}, err
	}
	in, ok := f.Installations[id]
	if !ok {
		return Installation{}, ErrNoInstallation
	}
	return in, nil
}

// Delete removes an installation and its cursor.
func (s *FileStorage) Delete(_ context.Context, id string) error {
	return s.update(func(f *storeFile) {
		delete(f.Installations, id)
		delete(f.Cursors, id)
	})
}

// List gives every installation, by id.
func (s *FileStorage) List(_ context.Context) ([]Installation, error) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	f, err := s.read()
	if err != nil {
		return nil, err
	}
	out := make([]Installation, 0, len(f.Installations))
	for _, in := range f.Installations {
		out = append(out, in)
	}
	slices.SortFunc(out, func(a, b Installation) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

// LastEventID is the last event handled for an installation.
func (s *FileStorage) LastEventID(_ context.Context, installation string) (string, error) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	f, err := s.read()
	if err != nil {
		return "", err
	}
	return f.Cursors[installation], nil
}

// SetLastEventID keeps the last event handled for an installation.
func (s *FileStorage) SetLastEventID(_ context.Context, installation, eventID string) error {
	return s.update(func(f *storeFile) { f.Cursors[installation] = eventID })
}

// storeFile is the content of a [FileStorage]'s file.
type storeFile struct {
	Installations map[string]Installation `json:"installations"`
	Cursors       map[string]string       `json:"cursors"`
}

// read reads the file; a missing file is an empty store.
func (s *FileStorage) read() (*storeFile, error) {
	f := &storeFile{Installations: map[string]Installation{}, Cursors: map[string]string{}}
	b, err := os.ReadFile(s.path) //nolint:gosec // G703: the path the developer gave FileStore
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the installations: %w", err)
	}
	if err = json.Unmarshal(b, f); err != nil {
		return nil, fmt.Errorf("failed to decode the installations: %w", err)
	}
	if f.Installations == nil {
		f.Installations = map[string]Installation{}
	}
	if f.Cursors == nil {
		f.Cursors = map[string]string{}
	}
	return f, nil
}

// update changes the file: read, change, then write to a temporary file
// renamed over it.
func (s *FileStorage) update(change func(*storeFile)) error {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	f, err := s.read()
	if err != nil {
		return err
	}
	change(f)
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode the installations: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), filepath.Base(s.path)+".*")
	if err != nil {
		return fmt.Errorf("failed to write the installations: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() //nolint:gosec // G703: next to the developer's path
	if err = tmp.Chmod(0o600); err == nil {
		_, err = tmp.Write(b)
	}
	if errClose := tmp.Close(); err == nil {
		err = errClose
	}
	if err == nil {
		err = os.Rename(tmp.Name(), s.path) //nolint:gosec // G703: the path the developer gave FileStore
	}
	if err != nil {
		return fmt.Errorf("failed to write the installations: %w", err)
	}
	return nil
}
