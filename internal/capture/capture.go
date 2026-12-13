package capture

import (
	"fmt"
	"io"
	"log"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Sunfea/lapcast/internal/config"
	"github.com/Sunfea/lapcast/internal/input"
	"github.com/Sunfea/lapcast/internal/stream"
)

type runningPipeline struct {
	cmds    []*exec.Cmd
	stdout  io.ReadCloser
	closers []io.Closer
	done    chan error
}

// Manager supervises the capture subprocess(es) (FFmpeg and/or GStreamer on Wayland)
// and dispatches either MJPEG frames or H.264 Annex-B samples.
type Manager struct {
	ffmpegPath string
	gstPath    string
	mjpegHub   *stream.Hub
	webrtcHub  *stream.WebRTCHub

	encoder string

	opMu     sync.Mutex
	mu       sync.Mutex
	cmds     []*exec.Cmd
	done     chan error
	platform platformState
}

// NewManager creates a capture Manager using the given ffmpeg and gst-launch-1.0 paths.
func NewManager(ffmpegPath, gstPath string, mjpegHub *stream.Hub, webrtcHub *stream.WebRTCHub) *Manager {
	encoder := "libx264"
	if ffmpegPath != "" {
		encoder = ProbeWorkingH264Encoder(ffmpegPath)
		log.Printf("selected H.264 encoder: %s", encoder)
	}
	return &Manager{
		ffmpegPath: ffmpegPath,
		gstPath:    gstPath,
		mjpegHub:   mjpegHub,
		webrtcHub:  webrtcHub,
		encoder:    encoder,
	}
}

// Start launches capture with the provided configuration unless Paused is true.
func (m *Manager) Start(cfg config.State) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.stopLocked()
	if cfg.Paused {
		return nil
	}
	return m.startLocked(cfg, true)
}

// Restart stops any running capture subprocess(es) and starts new ones with cfg.
func (m *Manager) Restart(cfg config.State) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.stopLocked()
	if cfg.Paused {
		return nil
	}
	return m.startLocked(cfg, true)
}

// Stop terminates the active capture subprocesses cleanly without tearing down
// reusable portal state (so Resume does not re-prompt).
func (m *Manager) Stop() {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.stopLocked()
}

// Close terminates the active capture subprocesses and releases persistent OS
// capture resources (such as the Wayland D-Bus ScreenCast session).
func (m *Manager) Close() {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.stopLocked()
	m.platform.close()
}

// InputController returns an input.Controller backed by the active OS capture session.
func (m *Manager) InputController() input.Controller {
	return &managerInputAdapter{m: m}
}

type managerInputAdapter struct {
	m *Manager
}

func (a *managerInputAdapter) MoveRelative(dx, dy float64) error {
	return a.m.MoveRelative(dx, dy)
}

func (a *managerInputAdapter) MouseButton(button string, pressed bool) error {
	return a.m.MouseButton(button, pressed)
}

func (a *managerInputAdapter) Scroll(dx, dy int) error {
	return a.m.Scroll(dx, dy)
}

func (a *managerInputAdapter) Keysym(keysym int32, pressed bool) error {
	return a.m.Keysym(keysym, pressed)
}

func (a *managerInputAdapter) Close() error {
	a.m.mu.Lock()
	ctrl := a.m.platform.inputController()
	a.m.mu.Unlock()
	if ctrl != nil {
		return ctrl.Close()
	}
	return nil
}

// MoveRelative delegates relative pointer motion to the active OS input controller.
func (m *Manager) MoveRelative(dx, dy float64) error {
	m.mu.Lock()
	ctrl := m.platform.inputController()
	m.mu.Unlock()
	if ctrl != nil {
		return ctrl.MoveRelative(dx, dy)
	}
	return nil
}

// MouseButton delegates mouse button events to the active OS input controller.
func (m *Manager) MouseButton(button string, pressed bool) error {
	m.mu.Lock()
	ctrl := m.platform.inputController()
	m.mu.Unlock()
	if ctrl != nil {
		return ctrl.MouseButton(button, pressed)
	}
	return nil
}

// Scroll delegates scroll events to the active OS input controller.
func (m *Manager) Scroll(dx, dy int) error {
	m.mu.Lock()
	ctrl := m.platform.inputController()
	m.mu.Unlock()
	if ctrl != nil {
		return ctrl.Scroll(dx, dy)
	}
	return nil
}

// Keysym delegates X11 keysym events to the active OS input controller.
func (m *Manager) Keysym(keysym int32, pressed bool) error {
	m.mu.Lock()
	ctrl := m.platform.inputController()
	m.mu.Unlock()
	if ctrl != nil {
		return ctrl.Keysym(keysym, pressed)
	}
	return nil
}

func (m *Manager) startLocked(cfg config.State, allowFallback bool) error {
	pipe, err := m.buildPipeline(cfg, m.encoder)
	if err != nil {
		return err
	}

	for _, c := range pipe.cmds {
		configureProcAttr(c)
	}

	// Start processes in pipeline order (producer before consumer).
	started := make([]*exec.Cmd, 0, len(pipe.cmds))
	for _, c := range pipe.cmds {
		if err := c.Start(); err != nil {
			for _, sc := range started {
				terminateProcess(sc, nil)
			}
			for _, cl := range pipe.closers {
				_ = cl.Close()
			}
			return fmt.Errorf("start capture process: %w", err)
		}
		started = append(started, c)
	}

	// Close parent-side pipe descriptors after child processes inherit them.
	for _, cl := range pipe.closers {
		_ = cl.Close()
	}

	done := make(chan error, 1)

	m.mu.Lock()
	m.cmds = started
	m.done = done
	m.mu.Unlock()

	var framesProduced atomic.Int64
	frameDur := time.Second / time.Duration(cfg.FPS)

	go func() {
		var splitErr error
		if cfg.Mode == "mjpeg" {
			splitErr = stream.SplitMJPEG(pipe.stdout, func(frame []byte) {
				framesProduced.Add(1)
				m.mjpegHub.Broadcast(frame)
			})
		} else {
			splitErr = stream.SplitH264(pipe.stdout, func(au []byte) {
				framesProduced.Add(1)
				m.webrtcHub.WriteSample(au, frameDur)
			})
		}
		if splitErr != nil {
			log.Printf("stream splitter stopped: %v", splitErr)
		}

		var waitErr error
		for i := len(started) - 1; i >= 0; i-- {
			if err := started[i].Wait(); err != nil && waitErr == nil {
				waitErr = err
			}
		}
		done <- waitErr

		// Automatic fallback to libx264 if a hardware encoder failed at startup.
		if allowFallback && cfg.Mode == "webrtc" && m.encoder != "libx264" && framesProduced.Load() == 0 && waitErr != nil {
			log.Printf("encoder %s failed at runtime (%v); falling back to libx264", m.encoder, waitErr)
			m.opMu.Lock()
			defer m.opMu.Unlock()
			m.mu.Lock()
			stillSame := m.done == done
			m.mu.Unlock()
			if stillSame {
				m.encoder = "libx264"
				m.cmds = nil
				m.done = nil
				if err := m.startLocked(cfg, false); err != nil {
					log.Printf("libx264 fallback failed: %v", err)
				}
			}
		}
	}()

	return nil
}

func (m *Manager) stopLocked() {
	m.mu.Lock()
	cmds := m.cmds
	done := m.done
	m.cmds = nil
	m.done = nil
	m.mu.Unlock()

	if len(cmds) == 0 {
		return
	}

	for _, c := range cmds {
		terminateProcessGroupOnly(c)
	}

	if done != nil {
		select {
		case <-done:
			return
		case <-time.After(1200 * time.Millisecond):
			for _, c := range cmds {
				killProcessGroupOnly(c)
			}
			select {
			case <-done:
			case <-time.After(400 * time.Millisecond):
			}
		}
	}
}
