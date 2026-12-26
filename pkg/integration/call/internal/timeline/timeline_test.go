package timeline_test

import (
	"testing"
	"testing/synctest"
	"time"

	"busypeople.tech/server/pkg/integration/call/internal/timeline"
)

const frame = 20 * time.Millisecond

// packetOf is an Opus packet of 20 ms told apart by a byte.
func packetOf(n byte) []byte {
	return []byte{0xf8, n}
}

// sender sends packets on a track, 20 ms apart unless told otherwise.
type sender struct {
	track *timeline.Track
	seq   uint16
	ts    uint32
}

// send sends packets first to last, as time goes by.
func (s *sender) send(first, last byte) {
	for n := first; n <= last; n++ {
		s.push(n)
		time.Sleep(frame)
	}
}

// push sends a packet now.
func (s *sender) push(n byte) {
	s.track.Push(s.seq, s.ts, packetOf(n))
	s.seq++
	s.ts += 960
}

// skip lets time go by without a packet.
func (s *sender) skip(frames int, lost bool) {
	time.Sleep(time.Duration(frames) * frame)
	s.ts += 960 * uint32(frames)
	if lost {
		s.seq += uint16(frames)
	}
}

// read collects a timeline: a byte per frame, 0 for silence, checking that
// the frames follow each other. It also gives the place of the first.
func read(t *testing.T, tl *timeline.Timeline) (time.Duration, []byte) {
	t.Helper()
	var at time.Duration
	var out []byte
	next := time.Duration(-1)
	for {
		f, ok := tl.Next()
		if !ok {
			return at, out
		}
		if next < 0 {
			at, next = f.At, f.At
		}
		if d := f.At - next; d < -time.Microsecond || d > time.Microsecond {
			t.Errorf("frame %d at %s, expected %s", len(out), f.At, next)
		}
		next = f.At + f.Duration
		if f.Silence {
			out = append(out, 0)
		} else {
			out = append(out, f.Opus[1])
		}
	}
}

// run runs a scenario and checks what is read after it: the place of the
// first frame, then the frames.
func run(t *testing.T, scenario func(tl *timeline.Timeline), at time.Duration, want ...byte) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		tl := timeline.New(time.Now())
		go func() {
			scenario(tl)
			tl.End()
		}()
		gotAt, got := read(t, tl)
		if gotAt != at || string(got) != string(want) {
			t.Errorf("read %v at %s\nwant %v at %s", got, gotAt, want, at)
		}
	})
}

func TestContinuous(t *testing.T) {
	run(t, func(tl *timeline.Timeline) {
		time.Sleep(time.Second)
		s := &sender{track: tl.Track(), seq: 65534, ts: 1<<32 - 960} // Both wrap.
		s.send(1, 5)
	}, time.Second, 1, 2, 3, 4, 5)
}

func TestHolesAreSilence(t *testing.T) {
	run(t, func(tl *timeline.Timeline) {
		s := &sender{track: tl.Track()}
		s.send(1, 2)
		s.skip(3, false) // The speaker's browser sends nothing.
		s.send(3, 3)
		s.skip(1, true) // A packet lost.
		s.send(4, 4)
		time.Sleep(2 * frame)
	}, 0, 1, 2, 0, 0, 0, 3, 0, 4, 0, 0)
}

func TestPaddingIsNeitherAudioNorLoss(t *testing.T) {
	run(t, func(tl *timeline.Timeline) {
		s := &sender{track: tl.Track()}
		s.send(1, 2)
		s.track.Push(s.seq, s.ts, nil)
		s.seq++
		s.send(3, 4)
	}, 0, 1, 2, 3, 4)
}

func TestOutOfOrderAndDuplicates(t *testing.T) {
	run(t, func(tl *timeline.Timeline) {
		tr := tl.Track()
		tr.Push(0, 0, packetOf(1))
		tr.Push(2, 1920, packetOf(3))
		tr.Push(1, 960, packetOf(2))
		tr.Push(1, 960, packetOf(9))
		tr.Push(3, 2880, packetOf(4))
		time.Sleep(4 * frame)
	}, 0, 1, 2, 3, 4)
}

func TestTooLateIsDropped(t *testing.T) {
	run(t, func(tl *timeline.Timeline) {
		s := &sender{track: tl.Track()}
		s.send(1, 1)
		s.skip(1, true)
		s.send(2, 20)
		s.track.Push(1, 960, packetOf(99))
	}, 0, 1, 0, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20)
}

func TestNewTrackStartsFromTheClock(t *testing.T) {
	run(t, func(tl *timeline.Timeline) {
		s := &sender{track: tl.Track(), ts: 5000}
		s.send(1, 2)
		time.Sleep(3 * frame) // The connection is lost.
		s = &sender{track: tl.Track(), seq: 40000, ts: 3_000_000_000}
		s.send(3, 4)
	}, 0, 1, 2, 0, 0, 0, 3, 4)
}

func TestSendersClockJumps(t *testing.T) {
	for _, jump := range []uint32{10 * timeline.Rate, 1<<32 - 10*timeline.Rate} {
		run(t, func(tl *timeline.Timeline) {
			s := &sender{track: tl.Track()}
			s.send(1, 2)
			s.ts += jump
			s.send(3, 4)
		}, 0, 1, 2, 3, 4)
	}
}

func TestBurstAfterAStallLosesNothing(t *testing.T) {
	want := []byte{1}
	for range 50 {
		want = append(want, 0)
	}
	for n := byte(2); n <= 60; n++ {
		want = append(want, n)
	}
	run(t, func(tl *timeline.Timeline) {
		s := &sender{track: tl.Track()}
		s.send(1, 1)
		time.Sleep(50 * frame)
		for n := byte(2); n <= 52; n++ {
			s.push(n)
		}
		time.Sleep(frame)
		s.send(53, 60)
	}, 0, want...)
}

func TestPauseSetsADriftRight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tl := timeline.New(time.Now())
		go func() {
			s := &sender{track: tl.Track()}
			// The sender's clock is 150 ms ahead after the first packet.
			s.send(1, 1)
			s.ts += 7200
			s.send(2, 2)
			// Then a pause: the next packet is at the clock's place again.
			s.skip(20, false)
			s.send(3, 3)
			tl.End()
		}()
		for {
			f, ok := tl.Next()
			if !ok {
				t.Fatal("the last packet was not read")
			}
			if !f.Silence && f.Opus[1] == 3 {
				if off := f.At - 22*frame; off < -frame || off > frame {
					t.Errorf("the packet is at %s, expected %s", f.At, 22*frame)
				}
				return
			}
		}
	})
}

func TestGivenAsTimeGoesBy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		tl := timeline.New(start)
		(&sender{track: tl.Track()}).push(1)
		for i := range 10 {
			f, ok := tl.Next()
			if !ok || f.Silence != (i > 0) {
				t.Fatalf("frame %d: %+v, %v", i, f, ok)
			}
			if late := time.Since(start) - f.At; late < timeline.Delay || late > timeline.Delay+frame {
				t.Errorf("frame %d given %s after its place", i, late)
			}
		}
	})
}

func TestSlowReader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tl := timeline.New(time.Now())
		s := &sender{track: tl.Track()}
		for range 4000 {
			s.push(1)
			time.Sleep(frame)
		}
		tl.End()
		_, got := read(t, tl)
		silent := 0
		for _, b := range got {
			if b == 0 {
				silent++
			}
		}
		if len(got) != 4000 || silent != 1000 {
			t.Errorf("read %d frames, %d of silence; want 4000 and 1000", len(got), silent)
		}
	})
}

func TestEndWithoutAudio(t *testing.T) {
	run(t, func(*timeline.Timeline) { time.Sleep(time.Second) }, 0)
}

func TestSamples(t *testing.T) {
	for _, c := range []struct {
		opus []byte
		want int64
	}{
		{nil, 0},
		{timeline.Silence(), 960},
		{[]byte{0x18}, 2880},       // SILK, 60 ms.
		{[]byte{0x60}, 480},        // Hybrid, 10 ms.
		{[]byte{0x80}, 120},        // CELT, 2.5 ms.
		{[]byte{0xf9}, 1920},       // Two frames of 20 ms.
		{[]byte{0xfb, 3}, 2880},    // Three.
		{[]byte{0xfb}, 0},          // Their number is missing.
		{[]byte{0xfb, 7}, 0},       // Over 120 ms.
		{[]byte{0xfb, 0x86}, 5760}, // 120 ms, variable bitrate.
	} {
		if got := timeline.Samples(c.opus); got != c.want {
			t.Errorf("Samples(%x) = %d, want %d", c.opus, got, c.want)
		}
	}
}
