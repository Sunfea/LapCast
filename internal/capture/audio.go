package capture

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"sync"

	"github.com/Sunfea/lapcast/internal/config"
	"github.com/Sunfea/lapcast/internal/stream"
)

// ErrAudioUnsupported is returned on platforms where system audio capture is not implemented.
var ErrAudioUnsupported = errors.New("system audio capture is not supported on this OS")

// AudioManager supervises the FFmpeg system audio capture subprocess and feeds
// Ogg Opus frames into the WebRTC audio track.
type AudioManager struct {
	ffmpegPath string
	webrtcHub  *stream.WebRTCHub

	opMu sync.Mutex
	mu   sync.Mutex
	cmd  *exec.Cmd
	done chan error
}

// NewAudioManager creates an AudioManager using the given ffmpeg path.
func NewAudioManager(ffmpegPath string, webrtcHub *stream.WebRTCHub) *AudioManager {
	return &AudioManager{
		ffmpegPath: ffmpegPath,
		webrtcHub:  webrtcHub,
	}
}

// Start launches system audio capture if Audio is enabled, Mode is "webrtc",
// and Paused is false.
func (a *AudioManager) Start(cfg config.State) error {
	a.opMu.Lock()
	defer a.opMu.Unlock()

	a.stopLocked()
	if !cfg.Audio || cfg.Mode != "webrtc" || cfg.Paused || a.webrtcHub == nil {
		return nil
	}
	if a.ffmpegPath == "" {
		return errors.New("ffmpeg not found in PATH")
	}

	cmd, err := buildAudioCommand(a.ffmpegPath)
	if err != nil {
		return err
	}
	configureProcAttr(cmd)
	cmd.Stderr = os.Stderr

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("audio stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start audio ffmpeg: %w", err)
	}

	done := make(chan error, 1)
	a.mu.Lock()
	a.cmd = cmd
	a.done = done
	a.mu.Unlock()

	go func() {
		if readErr := stream.ReadOggOpus(stdout, a.webrtcHub.WriteAudioSample); readErr != nil {
			log.Printf("warning: audio stream reader stopped: %v", readErr)
		}
		err := cmd.Wait()
		done <- err
	}()

	return nil
}

// Stop terminates the active audio capture subprocess cleanly.
func (a *AudioManager) Stop() {
	a.opMu.Lock()
	defer a.opMu.Unlock()

	a.stopLocked()
}

func (a *AudioManager) stopLocked() {
	a.mu.Lock()
	cmd := a.cmd
	done := a.done
	a.cmd = nil
	a.done = nil
	a.mu.Unlock()

	if cmd != nil {
		terminateProcess(cmd, done)
	}
}
