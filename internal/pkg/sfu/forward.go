package sfu

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
	"github.com/pion/webrtc/v4"
)

// Simulcast encodings, lowest first, and the quality each one is.
var (
	ridOrder   = []string{"q", "h", "f"}
	qualityRID = map[string]string{QualityLow: "q", QualityMedium: "h", QualityHigh: "f"}
)

// keyframeInterval spaces the keyframe requests of a forwarded track.
const keyframeInterval = 500 * time.Millisecond

// Liveness of the simulcast layers. A browser pauses its higher layers
// when its bandwidth estimate drops, without ending their tracks: a track
// forwarding a paused layer would get no packet at all. So the forwarded
// tracks only pick layers that send, checked every [layerCheckInterval].
const (
	// layerLiveWindow is how long a layer stays live after its last
	// packet. A camera sends several packets a frame, at 15 fps or more:
	// a second without any is a paused layer, not a slow one.
	layerLiveWindow = time.Second
	// layerResumeHold is how long a layer that paused must send again
	// before the tracks move back to it, while another layer sends: it
	// does not take them back on its first packets. A browser resumes a
	// layer when its bandwidth estimate rises, and may pause it again
	// right after; each move costs a keyframe and a short freeze, so the
	// tracks wait for the layer to keep sending. A layer that never paused
	// is not held: a call's first seconds get the asked layer at once.
	layerResumeHold = 2 * time.Second
	// layerCheckInterval spaces the checks of the layers: a track whose
	// layer paused moves to another one within layerLiveWindow and this
	// interval, plus the keyframe it waits for.
	layerCheckInterval = 500 * time.Millisecond
)

// epoch is the origin of the layers' packet times: a monotonic clock,
// unlike the wall clock of UnixNano.
var epoch = time.Now()

func monotonic() int64 {
	return int64(time.Since(epoch))
}

// source is a track a device publishes (audio, video or screen): its
// layers (one, or three with simulcast) and the tracks forwarding it.
// It outlives the publish connection, so a device that reconnects takes
// its forwarded tracks back.
type source struct {
	owner *participant
	name  string
	kind  webrtc.RTPCodecType
	codec webrtc.RTPCodecCapability

	mu     sync.RWMutex
	layers map[string]*layer
	downs  []*downTrack

	// loudest is the loudest audio level since the last speaking tick
	// (-1: no packet); lastLevel the level last told (room loop).
	loudest   atomic.Int32
	lastLevel int

	// bytesIn counts the payload bytes received since the last metrics
	// flush.
	bytesIn atomic.Uint64
}

func newSource(p *participant, name string, kind webrtc.RTPCodecType, codec webrtc.RTPCodecCapability) *source {
	s := &source{owner: p, name: name, kind: kind, codec: codec, layers: map[string]*layer{}}
	s.loudest.Store(-1)
	return s
}

// addLayer adds a received track, replacing the layer of the same RID.
func (s *source) addLayer(t *webrtc.TrackRemote, recv *webrtc.RTPReceiver, pc *webrtc.PeerConnection) *layer {
	l := &layer{src: s, rid: t.RID(), track: t, pc: pc}
	// The track comes with its first packet.
	l.added = monotonic()
	l.lastPacket.Store(l.added)
	l.sendingSince.Store(l.added)
	if s.kind == webrtc.RTPCodecTypeAudio {
		for _, ext := range recv.GetParameters().HeaderExtensions {
			if ext.URI == sdp.AudioLevelURI {
				l.levelID = uint8(ext.ID)
			}
		}
	}
	s.mu.Lock()
	s.layers[l.rid] = l
	s.mu.Unlock()
	return l
}

func (s *source) removeLayer(l *layer) {
	s.mu.Lock()
	if s.layers[l.rid] == l {
		delete(s.layers, l.rid)
	}
	s.mu.Unlock()
	s.refreshWants()
}

// simulcast tells whether the source has several layers to pick from.
func (s *source) simulcast() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.layers) > 1
}

// audio tells whether the source is a microphone.
func (s *source) audio() bool {
	return s.name == SourceAudio && s.kind == webrtc.RTPCodecTypeAudio
}

// live tells whether the source receives anything.
func (s *source) live() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.layers) > 0
}

func (s *source) layer(rid string) *layer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.layers[rid]
}

// pick is the layer closest to a quality: the one asked for, else the
// nearest lower one, else the nearest higher one. It picks among the
// layers that send and are not resuming, else among those that send at
// all, else (every layer silent, a short gap) among all of them: a source
// is never left without a layer.
func (s *source) pick(quality string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.layers) <= 1 {
		for rid := range s.layers {
			return rid
		}
		return ""
	}
	want, ok := qualityRID[quality]
	if !ok {
		want = qualityRID[QualityMedium]
	}
	at := 0
	for n, rid := range ridOrder {
		if rid == want {
			at = n
		}
	}
	now := monotonic()
	for _, usable := range []func(*layer) bool{
		func(l *layer) bool { return l.live(now) && !l.resuming(now) },
		func(l *layer) bool { return l.live(now) },
	} {
		if rid := s.nearest(at, usable); rid != "" {
			return rid
		}
	}
	if rid := s.nearest(at, func(*layer) bool { return true }); rid != "" {
		return rid
	}
	for rid := range s.layers {
		return rid
	}
	return ""
}

// nearest is the usable layer nearest to the one at an index of
// [ridOrder], lower first; "" when none is usable. s.mu is held.
func (s *source) nearest(at int, usable func(*layer) bool) string {
	for step := range ridOrder {
		for _, n := range []int{at - step, at + step} {
			if n < 0 || n >= len(ridOrder) {
				continue
			}
			if l := s.layers[ridOrder[n]]; l != nil && usable(l) {
				return ridOrder[n]
			}
		}
	}
	return ""
}

func (s *source) attach(d *downTrack) {
	s.mu.Lock()
	s.downs = append(append([]*downTrack{}, s.downs...), d)
	s.mu.Unlock()
	d.setWant(s.pick(d.quality()))
}

func (s *source) detach(d *downTrack) {
	s.mu.Lock()
	downs := make([]*downTrack, 0, len(s.downs))
	for _, x := range s.downs {
		if x != d {
			downs = append(downs, x)
		}
	}
	s.downs = downs
	s.mu.Unlock()
}

// refreshWants points the forwarded tracks at the layers they asked for,
// after the layers changed, or paused or resumed (room's layer check).
func (s *source) refreshWants() {
	s.mu.RLock()
	downs := s.downs
	s.mu.RUnlock()
	for _, d := range downs {
		d.setWant(s.pick(d.quality()))
	}
}

// forward writes a packet of a layer to the forwarded tracks, with its
// extended sequence number and whether it is the layer's newest so far
// (see [layer.extend]).
func (s *source) forward(l *layer, pkt *rtp.Packet, ext uint64, fresh bool) {
	s.mu.RLock()
	downs := s.downs
	s.mu.RUnlock()
	for _, d := range downs {
		d.write(l, pkt, ext, fresh)
	}
}

// noteLevel keeps the loudest level of a speaking tick, from an RFC 6464
// level (0 is the loudest, 127 silence): 0 is silence, 127 the loudest.
func (s *source) noteLevel(raw uint8) {
	loud := int32(127 - raw&0x7f)
	for {
		cur := s.loudest.Load()
		if loud <= cur || s.loudest.CompareAndSwap(cur, loud) {
			return
		}
	}
}

// takeLevel is the loudest level since the last tick, 0 without packets
// (DTX silence).
func (s *source) takeLevel() int {
	return max(0, int(s.loudest.Swap(-1)))
}

// layer is a received track: a simulcast encoding, or the whole source.
type layer struct {
	src     *source
	rid     string
	track   *webrtc.TrackRemote
	pc      *webrtc.PeerConnection
	levelID uint8

	lastPLI atomic.Int64
	// added is when the layer came, lastPacket when its last packet came,
	// and sendingSince when it last started sending again after a gap
	// longer than [layerLiveWindow] (added when it never paused), all
	// [monotonic] times. The atomics are written by read only.
	added        int64
	lastPacket   atomic.Int64
	sendingSince atomic.Int64

	// highest is the newest extended sequence number received, 0 before
	// the first packet. Only read uses it.
	highest uint64
}

// live tells whether the layer sent within [layerLiveWindow].
func (l *layer) live(now int64) bool {
	return now-l.lastPacket.Load() < int64(layerLiveWindow)
}

// resuming tells whether the layer paused and has been sending again for
// less than [layerResumeHold].
func (l *layer) resuming(now int64) bool {
	since := l.sendingSince.Load()
	return since != l.added && now-since < int64(layerResumeHold)
}

// received notes a packet of the layer.
func (l *layer) received() {
	now := monotonic()
	if now-l.lastPacket.Load() >= int64(layerLiveWindow) {
		l.sendingSince.Store(now)
	}
	l.lastPacket.Store(now)
}

// extend gives a packet's extended sequence number, which counts the
// rollovers of its 16 bits, and whether the packet is newer than every
// packet of the layer before it (fresh), noting it if so. A packet that
// is not came late: a retransmission of a lost packet, or one reordered
// on the way. Sequence numbers are taken as moving less than half their
// range between packets.
func (l *layer) extend(seq uint16) (uint64, bool) {
	if l.highest == 0 {
		// The first packet starts past one rollover, so that late packets
		// before it stay above 0.
		l.highest = 1<<16 | uint64(seq)
		return l.highest, true
	}
	diff := int64(int16(seq - uint16(l.highest)))
	if diff <= 0 {
		return l.highest - uint64(-diff), false
	}
	l.highest += uint64(diff)
	return l.highest, true
}

// read forwards the layer's packets until its connection closes. Header
// extensions are dropped: their ids are negotiated per connection. A
// packet that came late is forwarded, for the subscribers' own loss
// recovery, but does not tell that the layer is sending: a retransmission
// may come after the browser paused the layer.
func (l *layer) read() {
	defer func() { l.src.owner.room.do(func() { l.src.removeLayer(l) }) }()
	for {
		pkt, _, err := l.track.ReadRTP()
		if err != nil {
			return
		}
		ext, fresh := l.extend(pkt.SequenceNumber)
		if fresh {
			l.received()
		}
		if l.levelID != 0 {
			if ext := pkt.GetExtension(l.levelID); len(ext) > 0 {
				var level rtp.AudioLevelExtension
				if level.Unmarshal(ext) == nil {
					l.src.noteLevel(level.Level)
				}
			}
		}
		pkt.Extension, pkt.Extensions, pkt.ExtensionProfile = false, nil, 0
		l.src.bytesIn.Add(uint64(len(pkt.Payload)))
		l.src.forward(l, pkt, ext, fresh)
	}
}

// keyframe asks the publisher for a keyframe of this layer, at most every
// [keyframeInterval].
func (l *layer) keyframe() {
	now := time.Now().UnixNano()
	last := l.lastPLI.Load()
	if now-last < int64(keyframeInterval) || !l.lastPLI.CompareAndSwap(last, now) {
		return
	}
	_ = l.pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: uint32(l.track.SSRC())}})
}

// downTrack forwards a source to one device: the layer it asked for,
// switching layers (or publisher connections) on keyframes, with
// continuous sequence numbers and timestamps.
type downTrack struct {
	src    *source
	local  *webrtc.TrackLocalStaticRTP
	sender *webrtc.RTPSender
	video  bool
	clock  uint32

	mu    sync.Mutex
	asked string
	want  string
	cur   *layer
	// switchExt is the extended sequence number, in cur, of the packet
	// the track switched to cur on.
	switchExt uint64
	seqOff    uint16
	tsOff     uint32
	lastSeq   uint16
	lastTS    uint32
	lastAt    time.Time
	// strict makes stop wait for the packet being sent, for none to follow
	// it: a bot hears nothing after a refusal.
	strict  bool
	stopped bool

	// bytesOut counts the payload bytes forwarded since the last metrics
	// flush.
	bytesOut atomic.Uint64
}

func newDownTrack(
	src *source, local *webrtc.TrackLocalStaticRTP, sender *webrtc.RTPSender, quality string,
) *downTrack {
	return &downTrack{
		src:    src,
		local:  local,
		sender: sender,
		video:  src.kind == webrtc.RTPCodecTypeVideo,
		clock:  src.codec.ClockRate,
		asked:  quality,
	}
}

func (d *downTrack) quality() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.asked
}

func (d *downTrack) setQuality(quality string) {
	d.mu.Lock()
	d.asked = quality
	d.mu.Unlock()
	d.setWant(d.src.pick(quality))
}

// setWant points the track at a layer; it switches on its next keyframe.
func (d *downTrack) setWant(rid string) {
	d.mu.Lock()
	changed := d.want != rid || d.cur == nil
	d.want = rid
	d.mu.Unlock()
	if changed && d.video {
		if l := d.src.layer(rid); l != nil {
			l.keyframe()
		}
	}
}

// write forwards a packet of a layer. It switches to the wanted layer on
// the start of a keyframe, but never on a packet that came late (not
// fresh): a retransmitted start of an old keyframe, whose other packets
// came long before, would start the track on an incomplete keyframe, and
// set its sequence numbers and timestamps back. A late packet of the
// current layer older than the switch to it is dropped: it belongs to
// before the switch, whose sequence numbers the previous layer took.
func (d *downTrack) write(l *layer, pkt *rtp.Packet, ext uint64, fresh bool) {
	d.mu.Lock()
	if d.stopped {
		d.mu.Unlock()
		return
	}
	if l != d.cur {
		if l.rid != d.want {
			d.mu.Unlock()
			return
		}
		if !fresh || d.video && !isKeyframe(d.src.codec.MimeType, pkt.Payload) {
			d.mu.Unlock()
			l.keyframe()
			return
		}
		d.switchTo(l, pkt, ext)
	} else if !fresh && ext < d.switchExt {
		d.mu.Unlock()
		return
	}
	out := &rtp.Packet{Header: pkt.Header, Payload: pkt.Payload, PaddingSize: pkt.PaddingSize}
	out.SequenceNumber = pkt.SequenceNumber + d.seqOff
	out.Timestamp = pkt.Timestamp + d.tsOff
	if int16(out.SequenceNumber-d.lastSeq) > 0 || d.lastAt.IsZero() {
		d.lastSeq, d.lastTS = out.SequenceNumber, out.Timestamp
	}
	d.lastAt = time.Now()
	if !d.strict {
		d.mu.Unlock()
	}
	err := d.local.WriteRTP(out)
	if d.strict {
		d.mu.Unlock()
	}
	if err == nil {
		d.bytesOut.Add(uint64(len(out.Payload)))
	}
}

// stop ends the track: it sends nothing more.
func (d *downTrack) stop() {
	d.mu.Lock()
	d.stopped = true
	d.mu.Unlock()
}

// switchTo starts forwarding another layer, right after the last packet
// sent.
func (d *downTrack) switchTo(l *layer, pkt *rtp.Packet, ext uint64) {
	d.cur, d.switchExt = l, ext
	if d.lastAt.IsZero() {
		return
	}
	elapsed := uint32(time.Since(d.lastAt).Seconds() * float64(d.clock))
	d.seqOff = d.lastSeq + 1 - pkt.SequenceNumber
	d.tsOff = d.lastTS + max(elapsed, 1) - pkt.Timestamp
}

// readRTCP relays the device's keyframe requests to the publisher.
func (d *downTrack) readRTCP() {
	for {
		pkts, _, err := d.sender.ReadRTCP()
		if err != nil {
			return
		}
		for _, pkt := range pkts {
			switch pkt.(type) {
			case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
				d.mu.Lock()
				rid := d.want
				d.mu.Unlock()
				if l := d.src.layer(rid); l != nil {
					l.keyframe()
				}
			}
		}
	}
}

// isKeyframe tells whether an RTP payload starts a keyframe.
func isKeyframe(mime string, payload []byte) bool {
	switch {
	case strings.EqualFold(mime, webrtc.MimeTypeVP8):
		return vp8Keyframe(payload)
	case strings.EqualFold(mime, webrtc.MimeTypeH264):
		return h264Keyframe(payload)
	}
	return true
}

// vp8Keyframe reads the VP8 payload descriptor (RFC 7741) and the frame
// tag of the first partition.
func vp8Keyframe(p []byte) bool {
	if len(p) < 1 {
		return false
	}
	start, partition := p[0]&0x10 != 0, p[0]&0x07
	i := vp8DescriptorSize(p)
	return start && partition == 0 && i > 0 && len(p) > i && p[i]&0x01 == 0
}

// vp8DescriptorSize is the size of a VP8 payload descriptor; 0 when
// truncated.
func vp8DescriptorSize(p []byte) int {
	if p[0]&0x80 == 0 {
		return 1
	}
	if len(p) < 3 {
		return 0
	}
	x, i := p[1], 2
	if x&0x80 != 0 {
		i++
		if p[2]&0x80 != 0 {
			i++
		}
	}
	if x&0x40 != 0 {
		i++
	}
	if x&0x30 != 0 {
		i++
	}
	return i
}

// h264Keyframe looks for an IDR slice or an SPS in a single NAL unit, an
// aggregation (STAP-A) or the first fragment (FU-A).
func h264Keyframe(p []byte) bool {
	const (
		nalIDR, nalSPS, nalSTAPA, nalFUA = 5, 7, 24, 28
	)
	if len(p) < 1 {
		return false
	}
	switch t := p[0] & 0x1f; t {
	case nalIDR, nalSPS:
		return true
	case nalSTAPA:
		for i := 1; i+2 < len(p); {
			size := int(p[i])<<8 | int(p[i+1])
			i += 2
			if inner := p[i] & 0x1f; inner == nalIDR || inner == nalSPS {
				return true
			}
			i += size
		}
	case nalFUA:
		return len(p) > 1 && p[1]&0x80 != 0 && (p[1]&0x1f == nalIDR || p[1]&0x1f == nalSPS)
	}
	return false
}

// flushBytes adds the bytes received since the last flush to the metrics.
func (s *source) flushBytes() {
	if n := s.bytesIn.Swap(0); n > 0 {
		MediaBytesTotal.Add(float64(n), "in", s.name)
	}
}

// flushBytes adds the bytes forwarded since the last flush to the metrics,
// and gives them.
func (d *downTrack) flushBytes() uint64 {
	n := d.bytesOut.Swap(0)
	if n > 0 {
		MediaBytesTotal.Add(float64(n), "out", d.src.name)
	}
	return n
}
