package stream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"github.com/pion/webrtc/v4/pkg/media/oggreader"
	"github.com/Sunfea/lapcast/internal/input"
)

// MaxH264AUSize caps a single H.264 access unit at 8 MB.
const MaxH264AUSize = 8 * 1024 * 1024

var annexBStartCode4 = []byte{0x00, 0x00, 0x00, 0x01}

// WebRTCHub manages a shared H.264 video track, an optional Opus audio track,
// and up to maxPeers simultaneous Pion WebRTC peer connections with zero
// external STUN/TURN servers.
type WebRTCHub struct {
	videoTrack     *webrtc.TrackLocalStaticSample
	audioTrack     *webrtc.TrackLocalStaticSample
	api            *webrtc.API
	maxPeers       int
	controlEnabled bool
	inputCtrl      input.Controller

	audioStarted     atomic.Bool
	mu               sync.Mutex
	peers            map[*webrtc.PeerConnection]struct{}
	activeController *webrtc.PeerConnection
}

// NewWebRTCHub creates a WebRTCHub for up to maxPeers simultaneous peers.
func NewWebRTCHub(maxPeers int, enableAudio bool, controlEnabled bool) (*WebRTCHub, error) {
	if maxPeers <= 0 {
		maxPeers = 2
	}

	videoTrack, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264},
		"video",
		"lapcast",
	)
	if err != nil {
		return nil, fmt.Errorf("create webrtc h264 track: %w", err)
	}

	var audioTrack *webrtc.TrackLocalStaticSample
	if enableAudio {
		audioTrack, err = webrtc.NewTrackLocalStaticSample(
			webrtc.RTPCodecCapability{
				MimeType:  webrtc.MimeTypeOpus,
				ClockRate: 48000,
				Channels:  2,
			},
			"audio",
			"lapcast",
		)
		if err != nil {
			return nil, fmt.Errorf("create webrtc opus track: %w", err)
		}
	}

	m := &webrtc.MediaEngine{}
	if err := m.RegisterDefaultCodecs(); err != nil {
		return nil, fmt.Errorf("register default codecs: %w", err)
	}

	api := webrtc.NewAPI(webrtc.WithMediaEngine(m))

	return &WebRTCHub{
		videoTrack:     videoTrack,
		audioTrack:     audioTrack,
		api:            api,
		maxPeers:       maxPeers,
		controlEnabled: controlEnabled,
		peers:          make(map[*webrtc.PeerConnection]struct{}),
	}, nil
}

// SetInputController sets the InputController used for incoming "input" DataChannel events.
func (h *WebRTCHub) SetInputController(ctrl input.Controller) {
	h.mu.Lock()
	h.inputCtrl = ctrl
	h.mu.Unlock()
}

// WriteSample writes an H.264 Annex-B access unit to all connected WebRTC peers.
func (h *WebRTCHub) WriteSample(au []byte, duration time.Duration) {
	if len(au) == 0 {
		return
	}
	_ = h.videoTrack.WriteSample(media.Sample{
		Data:     au,
		Duration: duration,
	})
}

// WriteAudioSample writes an Opus audio frame to all connected WebRTC peers.
func (h *WebRTCHub) WriteAudioSample(data []byte, duration time.Duration) {
	if h.audioTrack == nil || len(data) == 0 {
		return
	}
	if duration <= 0 {
		duration = 20 * time.Millisecond
	}
	if err := h.audioTrack.WriteSample(media.Sample{
		Data:     data,
		Duration: duration,
	}); err != nil {
		log.Printf("warning: webrtc audio write error: %v", err)
		return
	}
	if h.audioStarted.CompareAndSwap(false, true) {
		log.Println("audio: streaming opus packets to WebRTC track")
	}
}

// HandleOffer accepts an SDP offer, creates a local-network-only PeerConnection
// (no STUN/TURN), gathers ICE candidates, and returns the complete SDP answer.
func (h *WebRTCHub) HandleOffer(ctx context.Context, offerSDP string) (string, error) {
	h.mu.Lock()
	if len(h.peers) >= h.maxPeers {
		h.mu.Unlock()
		return "", ErrHubFull
	}

	pc, err := h.api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		h.mu.Unlock()
		return "", fmt.Errorf("new peer connection: %w", err)
	}
	h.peers[pc] = struct{}{}
	h.mu.Unlock()

	cleanupOnErr := true
	defer func() {
		if cleanupOnErr {
			h.removePeer(pc)
		}
	}()

	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		switch state {
		case webrtc.PeerConnectionStateFailed,
			webrtc.PeerConnectionStateClosed:
			h.removePeer(pc)
		}
	})

	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != "input" {
			return
		}
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			if !h.controlEnabled || h.inputCtrl == nil {
				return
			}
			if !h.claimController(pc) {
				return
			}
			h.handleInputMessage(msg.Data)
		})
	})

	if _, err := pc.AddTrack(h.videoTrack); err != nil {
		return "", fmt.Errorf("add video track: %w", err)
	}
	if h.audioTrack != nil {
		if _, err := pc.AddTrack(h.audioTrack); err != nil {
			return "", fmt.Errorf("add audio track: %w", err)
		}
	}

	offer := webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  offerSDP,
	}
	if err := pc.SetRemoteDescription(offer); err != nil {
		return "", fmt.Errorf("set remote description: %w", err)
	}

	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		return "", fmt.Errorf("create answer: %w", err)
	}

	gatherComplete := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(answer); err != nil {
		return "", fmt.Errorf("set local description: %w", err)
	}

	select {
	case <-gatherComplete:
	case <-time.After(3 * time.Second):
	case <-ctx.Done():
		return "", ctx.Err()
	}

	localDesc := pc.LocalDescription()
	if localDesc == nil {
		return "", errors.New("missing local description")
	}

	cleanupOnErr = false
	return localDesc.SDP, nil
}

// Close terminates all active WebRTC peer connections.
func (h *WebRTCHub) Close() {
	h.mu.Lock()
	peers := make([]*webrtc.PeerConnection, 0, len(h.peers))
	for pc := range h.peers {
		peers = append(peers, pc)
	}
	h.peers = make(map[*webrtc.PeerConnection]struct{})
	h.mu.Unlock()

	for _, pc := range peers {
		_ = pc.Close()
	}
}

func (h *WebRTCHub) removePeer(pc *webrtc.PeerConnection) {
	h.mu.Lock()
	_, exists := h.peers[pc]
	if exists {
		delete(h.peers, pc)
	}
	if h.activeController == pc {
		h.activeController = nil
	}
	h.mu.Unlock()

	if exists {
		_ = pc.Close()
	}
}

func (h *WebRTCHub) claimController(pc *webrtc.PeerConnection) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.activeController == nil {
		h.activeController = pc
		return true
	}
	return h.activeController == pc
}

type inputEvent struct {
	Type string  `json:"t"`
	DX   float64 `json:"dx"`
	DY   float64 `json:"dy"`
	Btn  string  `json:"b"`
	Down *bool   `json:"down"`
	Sym  int32   `json:"sym"`
	Text string  `json:"text"`
}

func (h *WebRTCHub) handleInputMessage(data []byte) {
	var ev inputEvent
	if err := json.Unmarshal(data, &ev); err != nil {
		return
	}

	switch ev.Type {
	case "move":
		_ = h.inputCtrl.MoveRelative(ev.DX, ev.DY)
	case "btn":
		if ev.Down != nil {
			_ = h.inputCtrl.MouseButton(ev.Btn, *ev.Down)
		} else {
			_ = h.inputCtrl.MouseButton(ev.Btn, true)
			_ = h.inputCtrl.MouseButton(ev.Btn, false)
		}
	case "click":
		_ = h.inputCtrl.MouseButton(ev.Btn, true)
		_ = h.inputCtrl.MouseButton(ev.Btn, false)
	case "scroll":
		_ = h.inputCtrl.Scroll(int(ev.DX), int(ev.DY))
	case "key":
		if ev.Text != "" {
			for _, r := range ev.Text {
				if r >= 0x20 && r <= 0x7E {
					_ = h.inputCtrl.Keysym(int32(r), true)
					_ = h.inputCtrl.Keysym(int32(r), false)
				}
			}
			return
		}
		if ev.Down != nil {
			_ = h.inputCtrl.Keysym(ev.Sym, *ev.Down)
		} else if ev.Sym != 0 {
			_ = h.inputCtrl.Keysym(ev.Sym, true)
			_ = h.inputCtrl.Keysym(ev.Sym, false)
		}
	}
}

// ReadOggOpus reads an Ogg Opus byte stream from r using Pion's oggreader
// and invokes onSample for each audio page payload.
func ReadOggOpus(r io.Reader, onSample func(data []byte, duration time.Duration)) error {
	ogg, _, err := oggreader.NewWith(r)
	if err != nil {
		if err == io.EOF {
			return nil
		}
		return err
	}

	var lastGranule uint64
	for {
		pageData, pageHeader, err := ogg.ParseNextPage()
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}

		if len(pageData) == 0 || bytes.HasPrefix(pageData, []byte("OpusTags")) {
			continue
		}

		duration := 20 * time.Millisecond
		if pageHeader != nil && pageHeader.GranulePosition > lastGranule && lastGranule > 0 {
			delta := pageHeader.GranulePosition - lastGranule
			if d := time.Duration(delta) * time.Second / 48000; d > 0 {
				duration = d
			}
		}
		if pageHeader != nil {
			lastGranule = pageHeader.GranulePosition
		}

		out := make([]byte, len(pageData))
		copy(out, pageData)
		onSample(out, duration)
	}
}

// SplitH264 reads an Annex-B H.264 byte stream from r, groups NAL units into
// complete Access Units (frames), and invokes onAU for each frame.
func SplitH264(r io.Reader, onAU func([]byte)) error {
	chunk := make([]byte, 64*1024)
	var streamBuf []byte
	var auBuf []byte
	var lastSPS []byte
	var lastPPS []byte

	hasVCL := false
	auIsIDR := false
	auHasSPS := false

	flushAU := func() {
		if !hasVCL || len(auBuf) == 0 {
			auBuf = auBuf[:0]
			hasVCL = false
			auIsIDR = false
			auHasSPS = false
			return
		}

		var out []byte
		if auIsIDR && !auHasSPS && len(lastSPS) > 0 && len(lastPPS) > 0 {
			out = make([]byte, len(lastSPS)+len(lastPPS)+len(auBuf))
			n := copy(out, lastSPS)
			n += copy(out[n:], lastPPS)
			copy(out[n:], auBuf)
		} else {
			out = make([]byte, len(auBuf))
			copy(out, auBuf)
		}

		onAU(out)
		auBuf = auBuf[:0]
		hasVCL = false
		auIsIDR = false
		auHasSPS = false
	}

	processNAL := func(nalBody []byte) {
		if len(nalBody) == 0 {
			return
		}
		nalType := nalBody[0] & 0x1F
		isFirstSlice := len(nalBody) > 1 && (nalBody[1]&0x80 != 0)

		if nalType == 7 {
			lastSPS = make([]byte, 4+len(nalBody))
			copy(lastSPS, annexBStartCode4)
			copy(lastSPS[4:], nalBody)
		} else if nalType == 8 {
			lastPPS = make([]byte, 4+len(nalBody))
			copy(lastPPS, annexBStartCode4)
			copy(lastPPS[4:], nalBody)
		}

		if hasVCL && (nalType == 9 || nalType == 7 || nalType == 8 || ((nalType == 1 || nalType == 5) && isFirstSlice)) {
			flushAU()
		}

		if len(auBuf)+4+len(nalBody) > MaxH264AUSize {
			auBuf = auBuf[:0]
			hasVCL = false
			auIsIDR = false
			auHasSPS = false
			return
		}

		auBuf = append(auBuf, annexBStartCode4...)
		auBuf = append(auBuf, nalBody...)

		switch nalType {
		case 7:
			auHasSPS = true
		case 5:
			hasVCL = true
			auIsIDR = true
		case 1:
			hasVCL = true
		}
	}

	for {
		n, err := r.Read(chunk)
		if n > 0 {
			streamBuf = append(streamBuf, chunk[:n]...)

			for {
				startIdx, startLen := findAnnexBStartCode(streamBuf)
				if startIdx < 0 {
					if len(streamBuf) > 3 {
						streamBuf = append(streamBuf[:0], streamBuf[len(streamBuf)-3:]...)
					}
					break
				}

				nalStart := startIdx + startLen
				nextIdx, _ := findAnnexBStartCode(streamBuf[nalStart:])
				if nextIdx < 0 {
					if startIdx > 0 {
						streamBuf = append(streamBuf[:0], streamBuf[startIdx:]...)
					}
					break
				}

				nalEnd := nalStart + nextIdx
				processNAL(streamBuf[nalStart:nalEnd])
				streamBuf = append(streamBuf[:0], streamBuf[nalEnd:]...)
			}
		}

		if err != nil {
			if err == io.EOF {
				if idx, scLen := findAnnexBStartCode(streamBuf); idx >= 0 && idx+scLen < len(streamBuf) {
					processNAL(bytes.TrimRight(streamBuf[idx+scLen:], "\x00"))
				}
				flushAU()
				return nil
			}
			return err
		}
	}
}

func findAnnexBStartCode(b []byte) (int, int) {
	for i := 0; i+2 < len(b); i++ {
		if b[i] == 0x00 && b[i+1] == 0x00 {
			if b[i+2] == 0x01 {
				return i, 3
			}
			if i+3 < len(b) && b[i+2] == 0x00 && b[i+3] == 0x01 {
				return i, 4
			}
		}
	}
	return -1, 0
}
