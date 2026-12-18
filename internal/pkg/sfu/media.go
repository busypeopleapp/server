package sfu

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/nack"
	"github.com/pion/sdp/v3"
	"github.com/pion/webrtc/v4"
)

// Loss recovery of the published tracks.
const (
	// maxNacksPerPacket is how many times the SFU asks the publisher for a
	// lost packet, one NACK every 100 ms (pion's interval). Without a cap,
	// pion asks again until the packet comes or its log moves past it: on
	// a simulcast layer the browser paused, no newer packet comes, so the
	// same holes were asked for every 100 ms without end, and the browser
	// spent its scarce uplink resending them. Four asks cover a 400 ms
	// round trip; a packet still missing after that is left to the
	// keyframe requests.
	maxNacksPerPacket = 4
	// srtpReplayWindow is how far behind the newest packet of a track a
	// packet may arrive and still be accepted, in packets. pion's 64 drops
	// a retransmission that comes after more than 64 newer packets, a
	// keyframe or two at 720p, as a replay: the hole stays and is asked
	// for again. Replay protection stays on.
	srtpReplayWindow = 1024
)

// newAPI builds the WebRTC stack: Opus with FEC and DTX and the audio
// level extension, VP8 then H.264 with simulcast, the default interceptors
// (NACK with at most [maxNacksPerPacket] asks per packet, RTCP reports,
// TWCC, stats), an SRTP replay window of [srtpReplayWindow] packets, and
// the UDP port range.
func newAPI(cfg Config) (*webrtc.API, error) {
	m := &webrtc.MediaEngine{}
	if err := registerCodecs(m); err != nil {
		return nil, err
	}
	if err := m.RegisterHeaderExtension(
		webrtc.RTPHeaderExtensionCapability{URI: sdp.AudioLevelURI}, webrtc.RTPCodecTypeAudio,
	); err != nil {
		return nil, fmt.Errorf("failed to register the audio level extension: %w", err)
	}
	if err := webrtc.ConfigureSimulcastExtensionHeaders(m); err != nil {
		return nil, fmt.Errorf("failed to register the simulcast extensions: %w", err)
	}
	registry := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptorsWithOptions(m, registry, webrtc.WithNackGeneratorOptions(
		nack.GeneratorMaxNacksPerPacket(maxNacksPerPacket),
	)); err != nil {
		return nil, fmt.Errorf("failed to register the interceptors: %w", err)
	}
	s := webrtc.SettingEngine{}
	s.SetSRTPReplayProtectionWindow(srtpReplayWindow)
	if err := s.SetEphemeralUDPPortRange(cfg.UDPPortMin, cfg.UDPPortMax); err != nil {
		return nil, fmt.Errorf("invalid UDP port range: %w", err)
	}
	if len(cfg.PublicIPs) > 0 {
		if err := s.SetICEAddressRewriteRules(webrtc.ICEAddressRewriteRule{
			External:        cfg.PublicIPs,
			AsCandidateType: webrtc.ICECandidateTypeHost,
			Mode:            webrtc.ICEAddressRewriteReplace,
		}); err != nil {
			return nil, fmt.Errorf("invalid public addresses: %w", err)
		}
	}
	return webrtc.NewAPI(
		webrtc.WithMediaEngine(m),
		webrtc.WithInterceptorRegistry(registry),
		webrtc.WithSettingEngine(s),
	), nil
}

// Payload types the SFU offers.
const (
	payloadOpus   = 111
	payloadVP8    = 96
	payloadH264   = 102
	payloadH264CB = 108
)

func registerCodecs(m *webrtc.MediaEngine) error {
	video := []webrtc.RTCPFeedback{
		{Type: "goog-remb"}, {Type: "ccm", Parameter: "fir"},
		{Type: "nack"}, {Type: "nack", Parameter: "pli"}, {Type: "transport-cc"},
	}
	codecs := []struct {
		params webrtc.RTPCodecParameters
		kind   webrtc.RTPCodecType
	}{
		{webrtc.RTPCodecParameters{PayloadType: payloadOpus,
			MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2,
			SDPFmtpLine:  "minptime=10;useinbandfec=1;usedtx=1",
			RTCPFeedback: []webrtc.RTCPFeedback{{Type: "transport-cc"}},
		}, webrtc.RTPCodecTypeAudio},
		{webrtc.RTPCodecParameters{PayloadType: payloadVP8,
			MimeType: webrtc.MimeTypeVP8, ClockRate: 90000, RTCPFeedback: video,
		}, webrtc.RTPCodecTypeVideo},
		{webrtc.RTPCodecParameters{PayloadType: payloadH264,
			MimeType: webrtc.MimeTypeH264, ClockRate: 90000, RTCPFeedback: video,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
		}, webrtc.RTPCodecTypeVideo},
		{webrtc.RTPCodecParameters{PayloadType: payloadH264CB,
			MimeType: webrtc.MimeTypeH264, ClockRate: 90000, RTCPFeedback: video,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42001f",
		}, webrtc.RTPCodecTypeVideo},
	}
	for _, c := range codecs {
		if err := m.RegisterCodec(c.params, c.kind); err != nil {
			return fmt.Errorf("failed to register %s: %w", c.params.MimeType, err)
		}
	}
	return nil
}

func (i *Instance) newPeerConnection(ice []webrtc.ICEServer) (*webrtc.PeerConnection, error) {
	pc, err := i.api.NewPeerConnection(webrtc.Configuration{
		ICEServers:    ice,
		BundlePolicy:  webrtc.BundlePolicyMaxBundle,
		RTCPMuxPolicy: webrtc.RTCPMuxPolicyRequire,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create a peer connection: %w", err)
	}
	return pc, nil
}

// stunServers keeps the STUN addresses of a comma-separated list.
func stunServers(raw string) []webrtc.ICEServer {
	var urls []string
	for u := range strings.SplitSeq(raw, ",") {
		if u = strings.TrimSpace(u); strings.HasPrefix(u, "stun:") || strings.HasPrefix(u, "stuns:") {
			urls = append(urls, u)
		}
	}
	if len(urls) == 0 {
		return nil
	}
	return []webrtc.ICEServer{{URLs: urls}}
}

// sourcesOf maps the active media sections of a publish offer to their
// sources, in order: the first audio section is the microphone, the first
// video section the camera, the second the screen. An audio call refuses
// active video sections.
func sourcesOf(desc *sdp.SessionDescription, kind string) (map[string]string, bool) {
	out := map[string]string{}
	audio, video := 0, 0
	for _, m := range desc.MediaDescriptions {
		mid, _ := m.Attribute(sdp.AttrKeyMID)
		if m.MediaName.Port.Value == 0 || !sending(m) {
			continue
		}
		switch m.MediaName.Media {
		case "audio":
			if audio == 0 {
				out[mid] = SourceAudio
			}
			audio++
		case "video":
			if kind == kindAudio {
				return nil, false
			}
			switch video {
			case 0:
				out[mid] = SourceVideo
			case 1:
				out[mid] = SourceScreen
			}
			video++
		}
	}
	return out, true
}

// kindAudio is the kind of audio calls, as room tokens carry it.
const kindAudio = "audio"

// sending tells whether the browser sends on a section of its offer.
func sending(m *sdp.MediaDescription) bool {
	for _, a := range m.Attributes {
		switch a.Key {
		case "recvonly", "inactive":
			return false
		}
	}
	return true
}

// ipLimiter counts the upgrades of each IP address in fixed windows.
type ipLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	counts map[string]*ipWindow
	swept  time.Time
}

type ipWindow struct {
	start time.Time
	n     int
}

func newIPLimiter(limit int, window time.Duration) *ipLimiter {
	return &ipLimiter{limit: limit, window: window, counts: map[string]*ipWindow{}}
}

func (l *ipLimiter) allow(ip string, now time.Time) bool {
	if parsed := net.ParseIP(ip); parsed == nil {
		ip = ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.swept) > l.window {
		for k, w := range l.counts {
			if now.Sub(w.start) >= l.window {
				delete(l.counts, k)
			}
		}
		l.swept = now
	}
	w := l.counts[ip]
	if w == nil || now.Sub(w.start) >= l.window {
		l.counts[ip] = &ipWindow{start: now, n: 1}
		return true
	}
	w.n++
	return w.n <= l.limit
}
