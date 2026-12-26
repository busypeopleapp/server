// Package timeline puts the Opus packets of a speaker on a continuous
// timeline: each at its place, the holes filled with silence, given back
// as time goes by. A speaker may come through several tracks one after the
// other (a lost connection, an answer changed): their timestamps have
// nothing in common, so each track starts from the clock.
package timeline

import (
	"slices"
	"sync"
	"time"
)

const (
	// Rate is the clock rate of Opus: samples a second.
	Rate = 48000
	// Delay is how long a packet is waited for before its place is given
	// as silence.
	Delay = 200 * time.Millisecond

	// silent is the length of a frame of silence: 20 ms.
	silent = Rate / 50
	// drift is how far from the clock a track may go before a pause is
	// used to set it right.
	drift = Rate / 10
	// ahead is how far after the clock a packet may be: past it, the
	// sender's clock jumped.
	ahead = 2 * Rate
	// maxQueue is how many packets wait to be read: a minute of them.
	// Past it, the oldest are dropped, and heard as silence.
	maxQueue = 3000
)

// Frame is a piece of a speaker's audio.
type Frame struct {
	// At is its place, from the timeline's start.
	At time.Duration
	// Duration is its length.
	Duration time.Duration
	// Opus is an Opus packet.
	Opus []byte
	// Silence tells the frame fills a hole: nothing was received.
	Silence bool
}

// Timeline is the audio of a speaker. Its positions are in samples since
// its start.
type Timeline struct {
	start time.Time

	mtx   sync.Mutex
	queue []packet
	// pos is the position of the next frame to give.
	pos     int64
	started bool
	ended   bool
	end     int64
	// wake is closed, and replaced, when the queue or the end changes.
	wake chan struct{}
}

// Track is a track carrying the speaker's audio.
type Track struct {
	timeline *Timeline
	started  bool
	// seq, ts and at are of the newest packet; end is where it ends.
	seq     uint16
	ts      uint32
	at, end int64
}

// packet is a packet at its place.
type packet struct {
	at, length int64
	opus       []byte
}

// New creates a timeline whose position 0 is at start.
func New(start time.Time) *Timeline {
	return &Timeline{start: start, wake: make(chan struct{})}
}

// Track starts a new track of the speaker.
func (t *Timeline) Track() *Track {
	return &Track{timeline: t}
}

// Push adds a packet received now: its RTP sequence number and timestamp,
// and its payload, which the timeline keeps.
func (tr *Track) Push(seq uint16, ts uint32, opus []byte) {
	t := tr.timeline
	t.mtx.Lock()
	defer t.mtx.Unlock()
	if t.ended {
		return
	}
	// Both numbers wrap: the signed difference is the distance.
	newer := !tr.started || int16(seq-tr.seq) > 0
	length := Samples(opus)
	if length == 0 {
		// Padding: a browser probing the network. Neither audio nor a loss.
		if newer && tr.started {
			tr.seq = seq
		}
		return
	}
	at := t.now()
	if tr.started {
		at = tr.at + int64(int32(ts-tr.ts))
	}
	if !newer {
		t.insert(packet{at: at, length: length, opus: opus})
		return
	}
	if !tr.started || t.astray(at, at-tr.end) {
		at = max(t.now(), t.tail())
	}
	tr.started, tr.seq, tr.ts, tr.at, tr.end = true, seq, ts, at, at+length
	if !t.started {
		t.started, t.pos = true, at
	}
	t.queue = append(t.queue, packet{at: at, length: length, opus: opus})
	if len(t.queue) > maxQueue {
		t.queue = slices.Delete(t.queue, 0, len(t.queue)-maxQueue)
	}
	t.signal()
}

// End ends the timeline now: what is left is given at once, with silence
// up to now.
func (t *Timeline) End() {
	t.mtx.Lock()
	defer t.mtx.Unlock()
	if t.ended {
		return
	}
	t.ended, t.end = true, t.now()
	t.signal()
}

// Next waits for the next frame: the first one is the first audio
// received, and each follows the one before without a hole. It is false
// once the timeline ended and everything was given.
func (t *Timeline) Next() (Frame, bool) {
	for {
		f, wait, wake := t.next()
		if f != nil {
			return *f, true
		}
		if wake == nil {
			return Frame{}, false
		}
		if wait <= 0 {
			<-wake
			continue
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-wake:
		}
		timer.Stop()
	}
}

// Samples is the length of an Opus packet in samples (RFC 6716, 3.1); 0
// for an empty or malformed one.
func Samples(opus []byte) int64 {
	if len(opus) == 0 {
		return 0
	}
	config := opus[0] >> 3
	var frame int64
	switch {
	case config < 12: // SILK: 10, 20, 40 or 60 ms.
		frame = [...]int64{480, 960, 1920, 2880}[config&3]
	case config < 16: // Hybrid: 10 or 20 ms.
		frame = [...]int64{480, 960}[config&1]
	default: // CELT: 2.5, 5, 10 or 20 ms.
		frame = [...]int64{120, 240, 480, 960}[config&3]
	}
	switch opus[0] & 3 {
	case 0:
		return frame
	case 1, 2:
		return 2 * frame
	}
	if len(opus) < 2 {
		return 0
	}
	n := int64(opus[1]&0x3f) * frame
	if n > Rate*120/1000 {
		return 0
	}
	return n
}

// Silence is an Opus packet of 20 ms of silence.
func Silence() []byte {
	return []byte{0xf8, 0xff, 0xfe}
}

// next is the next frame, when it is time; else how long to wait for it
// (0: until something changes), and what tells of a change: nil once
// everything was given.
func (t *Timeline) next() (*Frame, time.Duration, <-chan struct{}) {
	t.mtx.Lock()
	defer t.mtx.Unlock()
	if !t.started {
		if t.ended {
			return nil, 0, nil
		}
		return nil, 0, t.wake
	}
	// What comes before due had its time to arrive.
	due := t.now() - samples(Delay)
	if len(t.queue) > 0 && t.queue[0].at < t.pos+silent {
		p := t.queue[0]
		if !t.ended && p.at > due {
			return nil, duration(p.at - due), t.wake
		}
		t.queue = slices.Delete(t.queue, 0, 1)
		return t.give(p.opus, p.length, false), 0, nil
	}
	if t.ended && len(t.queue) == 0 && t.pos+silent > t.end {
		return nil, 0, nil
	}
	if !t.ended && t.pos+silent > due {
		return nil, duration(t.pos + silent - due), t.wake
	}
	return t.give(Silence(), silent, true), 0, nil
}

// give is the frame at the current position, which moves past it.
func (t *Timeline) give(opus []byte, length int64, silence bool) *Frame {
	f := &Frame{At: duration(t.pos), Duration: duration(length), Opus: opus, Silence: silence}
	t.pos += length
	return f
}

// astray tells a track's next packet cannot stay where its timestamp puts
// it: over what was given or queued, far after the clock, or away from it
// after a pause of the speaker, when moving it is not heard.
func (t *Timeline) astray(at, pause int64) bool {
	off := at - t.now()
	return at <= t.tail()-silent || off > ahead || pause >= silent && (off > drift || off < -drift)
}

// insert puts a packet that comes after a newer one at its place, if it is
// still free.
func (t *Timeline) insert(p packet) {
	if p.at < t.pos {
		return
	}
	i, _ := slices.BinarySearchFunc(t.queue, p.at, func(q packet, at int64) int { return int(q.at - at) })
	if i < len(t.queue) && t.queue[i].at < p.at+p.length {
		return
	}
	if i > 0 && t.queue[i-1].at+t.queue[i-1].length > p.at {
		return
	}
	t.queue = slices.Insert(t.queue, i, p)
	t.signal()
}

// tail is where what is queued ends.
func (t *Timeline) tail() int64 {
	if n := len(t.queue); n > 0 {
		return t.queue[n-1].at + t.queue[n-1].length
	}
	return t.pos
}

// now is the position of the clock.
func (t *Timeline) now() int64 {
	return samples(time.Since(t.start))
}

// signal wakes the reader.
func (t *Timeline) signal() {
	close(t.wake)
	t.wake = make(chan struct{})
}

// samples is a duration in samples.
func samples(d time.Duration) int64 {
	return int64(d) * 3 / 62500 // 48000 samples a second.
}

// duration is a number of samples as a duration, rounded up.
func duration(n int64) time.Duration {
	return time.Duration((n*62500 + 2) / 3)
}
