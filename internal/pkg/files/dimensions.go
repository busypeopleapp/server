package files

import (
	"image"
	"io"
	"math"

	"github.com/jackc/pgx/v5/pgtype"

	"busypeople.tech/server/internal/pkg/db"
)

// dimensionsProbe reads an image's pixel dimensions off a body as it
// streams to the storage backend.
//
// The bytes are teed through a pipe into [image.DecodeConfig] running in
// its own goroutine, so the header is parsed without buffering the body
// or re-reading the stored object afterwards — whatever the file's size.
// Once the header is parsed the goroutine keeps draining the pipe so the
// upload is never held up by it.
type dimensionsProbe struct {
	writer *io.PipeWriter
	done   chan image.Config
}

func newDimensionsProbe() *dimensionsProbe {
	reader, writer := io.Pipe()
	p := &dimensionsProbe{writer: writer, done: make(chan image.Config, 1)}
	go func() {
		cfg, _, err := image.DecodeConfig(reader)
		if err != nil {
			cfg = image.Config{}
		}
		// Keep consuming so the uploading side never blocks; the error
		// is the one result() closed the pipe with, already handled.
		_, _ = io.Copy(io.Discard, reader)
		p.done <- cfg
	}()
	return p
}

// Write feeds the probe. It never fails: a probe that cannot decode the
// image yields no dimensions, it must not fail the upload.
func (p *dimensionsProbe) Write(b []byte) (int, error) {
	_, _ = p.writer.Write(b)
	return len(b), nil
}

// result closes the probe and returns the decoded dimensions, or two
// NULLs when the body was not a decodable image or the upload failed. A
// nil probe — the file was not an image — also yields NULLs.
func (p *dimensionsProbe) result(uploadErr error) (pgtype.Int4, pgtype.Int4) {
	if p == nil {
		return pgtype.Int4{}, pgtype.Int4{}
	}
	_ = p.writer.CloseWithError(uploadErr)
	cfg := <-p.done
	if uploadErr != nil ||
		cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > math.MaxInt32 || cfg.Height > math.MaxInt32 {
		return pgtype.Int4{}, pgtype.Int4{}
	}
	return db.FromInt4(int32(cfg.Width)), db.FromInt4(int32(cfg.Height))
}
