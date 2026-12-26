package call

import (
	"fmt"
	"io"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4/pkg/media/oggwriter"

	"busypeople.tech/server/pkg/integration/call/internal/timeline"
)

// OggWriter writes frames as an Ogg Opus file, which most players and
// speech services read, without decoding them.
type OggWriter struct {
	ogg *oggwriter.OggWriter
	pos time.Duration
}

// NewOggWriter writes the header of an Ogg Opus file to w.
func NewOggWriter(w io.Writer) (*OggWriter, error) {
	ogg, err := oggwriter.NewWith(w, timeline.Rate, 2)
	if err != nil {
		return nil, fmt.Errorf("failed to write the header: %w", err)
	}
	return &OggWriter{ogg: ogg}, nil
}

// WriteFrame writes a frame at its place in the file, after silence when
// the file does not reach it yet: the files of a call's speakers all start
// with the call ([Call.Start]).
func (o *OggWriter) WriteFrame(f Frame) error {
	silent := Frame{Opus: timeline.Silence(), Duration: 20 * time.Millisecond}
	// Half a millisecond absorbs what durations round.
	for o.pos+silent.Duration <= f.At+time.Millisecond/2 {
		if err := o.write(silent); err != nil {
			return err
		}
	}
	return o.write(f)
}

// WriteOgg writes the audio of the speaker as an Ogg Opus file, until the
// end of the call. The file starts with the call: silence comes before
// their first audio.
func (s *Speaker) WriteOgg(w io.Writer) error {
	o, err := NewOggWriter(w)
	if err != nil {
		return err
	}
	for f := range s.Frames() {
		if err = o.WriteFrame(f); err != nil {
			return err
		}
	}
	return nil
}

// write writes a frame after the last one.
func (o *OggWriter) write(f Frame) error {
	if err := o.ogg.WriteRTP(&rtp.Packet{Payload: f.Opus}); err != nil {
		return fmt.Errorf("failed to write the audio: %w", err)
	}
	o.pos += f.Duration
	return nil
}
