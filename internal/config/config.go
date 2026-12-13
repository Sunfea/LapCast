package config

import (
	"fmt"
	"sync"
)

// State holds a snapshot of the runtime configuration.
type State struct {
	Port           int    `json:"port"`
	FPS            int    `json:"fps"`
	Resolution     string `json:"resolution"`
	Source         string `json:"source"`
	Mode           string `json:"mode"`
	Bitrate        string `json:"bitrate"`
	Cursor         bool   `json:"cursor"`
	Audio          bool   `json:"audio"`
	Paused         bool   `json:"paused"`
	HTTPS          bool   `json:"https"`
	ControlEnabled bool   `json:"controlEnabled"`
}

// ScaleWidth returns the target horizontal pixel width for the configured resolution.
func (s State) ScaleWidth() int {
	if s.Resolution == "1080p" {
		return 1920
	}
	return 1280
}

// ScaleHeight returns the target 16:9 vertical pixel height for the configured resolution.
func (s State) ScaleHeight() int {
	if s.Resolution == "1080p" {
		return 1080
	}
	return 720
}

// TargetBitrateKbps returns the target H.264 bitrate in kbps for the configured
// bitrate preset and resolution.
func (s State) TargetBitrateKbps() int {
	switch s.Bitrate {
	case "low":
		return 1200
	case "medium":
		return 2500
	case "high":
		return 5000
	default: // "auto"
		if s.Resolution == "1080p" {
			return 4000
		}
		return 2500
	}
}

// Config provides thread-safe access to runtime streaming settings.
type Config struct {
	mu    sync.RWMutex
	state State
}

// New creates a Config from an initial State after validating its fields.
func New(initial State) (*Config, error) {
	if initial.Mode == "" {
		initial.Mode = "webrtc"
	}
	if initial.Bitrate == "" {
		initial.Bitrate = "auto"
	}
	if err := validateState(initial); err != nil {
		return nil, err
	}
	return &Config{state: initial}, nil
}

// Snapshot returns a thread-safe copy of the current configuration.
func (c *Config) Snapshot() State {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.state
}

// Update applies a mutation function to a copy of the state, validates it,
// and commits it atomically.
func (c *Config) Update(fn func(*State)) (State, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	next := c.state
	fn(&next)
	if err := validateState(next); err != nil {
		return c.state, err
	}
	c.state = next
	return c.state, nil
}

func validateState(s State) error {
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Errorf("invalid port %d: must be 1-65535", s.Port)
	}
	if s.FPS != 15 && s.FPS != 30 && s.FPS != 60 {
		return fmt.Errorf("invalid fps %d: must be 15, 30, or 60", s.FPS)
	}
	if s.Resolution != "720p" && s.Resolution != "1080p" {
		return fmt.Errorf("invalid resolution %q: must be '720p' or '1080p'", s.Resolution)
	}
	if s.Mode != "webrtc" && s.Mode != "mjpeg" {
		return fmt.Errorf("invalid mode %q: must be 'webrtc' or 'mjpeg'", s.Mode)
	}
	switch s.Bitrate {
	case "low", "medium", "high", "auto":
	default:
		return fmt.Errorf("invalid bitrate %q: must be 'low', 'medium', 'high', or 'auto'", s.Bitrate)
	}
	if s.Source == "" {
		return fmt.Errorf("source must not be empty")
	}
	return nil
}
