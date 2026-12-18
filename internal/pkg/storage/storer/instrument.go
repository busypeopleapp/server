package storer

import (
	"context"
	"io"
	"time"
)

// Instrument wraps a driver to measure its operations, under the label of
// its backend (`s3`, `local`).
func Instrument(d Driver, backend string) Driver {
	return &measured{driver: d, backend: backend}
}

// measured is a [Driver] counting and timing the operations of another.
type measured struct {
	driver  Driver
	backend string
}

// Delete implements [Driver].
func (m *measured) Delete(ctx context.Context, path string) error {
	start := time.Now()
	err := m.driver.Delete(ctx, path)
	m.record("delete", start, err)
	return err
}

// Exists implements [Driver].
func (m *measured) Exists(ctx context.Context, path string) (bool, error) {
	start := time.Now()
	ok, err := m.driver.Exists(ctx, path)
	m.record("exists", start, err)
	return ok, err
}

// Get implements [Driver].
func (m *measured) Get(ctx context.Context, path string) (io.ReadCloser, error) {
	start := time.Now()
	r, err := m.driver.Get(ctx, path)
	m.record("get", start, err)
	return r, err
}

// Put implements [Driver]. Its duration includes reading `content`: an
// upload streams the client's request body straight to the backend, so it
// mostly measures how fast the client sends, not the backend. Telling the
// two apart would mean timing the backend's waits on their own, which is
// not worth it: watch the get and delete durations for the backend.
func (m *measured) Put(ctx context.Context, path string, content io.Reader) error {
	start := time.Now()
	err := m.driver.Put(ctx, path, content)
	m.record("put", start, err)
	return err
}

func (m *measured) record(op string, start time.Time, err error) {
	result := "ok"
	if err != nil {
		result = "error"
	}
	OpsTotal.Inc(m.backend, op, result)
	OpsDurationSeconds.Since(start, m.backend, op)
}
