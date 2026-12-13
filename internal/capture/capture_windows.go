//go:build windows

package capture

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"github.com/Sunfea/lapcast/internal/config"
	"github.com/Sunfea/lapcast/internal/input"
)

type platformState struct{}

func (p *platformState) close() {}

func (p *platformState) inputController() input.Controller {
	return input.NewNoopController()
}

// ResolveSource resolves "auto" to "ddagrab" on Windows.
func ResolveSource(source string) string {
	if source == "auto" {
		return "ddagrab"
	}
	return source
}

func (m *Manager) buildPipeline(cfg config.State, encoder string) (*runningPipeline, error) {
	if m.ffmpegPath == "" {
		return nil, fmt.Errorf("ffmpeg not found in PATH")
	}
	resolved := ResolveSource(cfg.Source)
	args := buildFFmpegArgs(resolved, cfg, encoder)
	cmd := exec.Command(m.ffmpegPath, args...)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg stdout pipe: %w", err)
	}
	return &runningPipeline{
		cmds:   []*exec.Cmd{cmd},
		stdout: stdout,
	}, nil
}

func buildFFmpegArgs(source string, cfg config.State, encoder string) []string {
	fpsStr := strconv.Itoa(cfg.FPS)
	scaleW := cfg.ScaleWidth()
	scaleH := cfg.ScaleHeight()

	drawMouse := "0"
	if cfg.Cursor {
		drawMouse = "1"
	}

	var args []string
	args = append(args, "-hide_banner", "-loglevel", "error")
	if cfg.Mode == "webrtc" {
		args = append(args, H264InputArgs(encoder)...)
	}

	switch source {
	case "ddagrab":
		args = append(args,
			"-f", "lavfi",
			"-i", fmt.Sprintf("ddagrab=framerate=%s:draw_mouse=%s,hwdownload,format=bgra", fpsStr, drawMouse),
		)
		if cfg.Mode == "webrtc" {
			args = append(args, "-vf", fmt.Sprintf("scale=%d:-2,%s", scaleW, H264FilterAppend(encoder)))
		} else {
			args = append(args, "-vf", fmt.Sprintf("scale=%d:-2", scaleW))
		}
	case "gdigrab":
		args = append(args,
			"-f", "gdigrab",
			"-draw_mouse", drawMouse,
			"-framerate", fpsStr,
			"-i", "desktop",
		)
		if cfg.Mode == "webrtc" {
			args = append(args, "-vf", fmt.Sprintf("scale=%d:-2,%s", scaleW, H264FilterAppend(encoder)))
		} else {
			args = append(args, "-vf", fmt.Sprintf("scale=%d:-2", scaleW))
		}
	default: // "test"
		args = append(args,
			"-re",
			"-f", "lavfi",
			"-i", fmt.Sprintf("testsrc2=size=%dx%d:rate=%s", scaleW, scaleH, fpsStr),
		)
		if cfg.Mode == "webrtc" {
			args = append(args, "-vf", H264FilterAppend(encoder))
		}
	}

	if cfg.Mode == "webrtc" {
		args = append(args, H264OutputArgs(encoder, cfg)...)
	} else {
		args = append(args, "-c:v", "mjpeg", "-q:v", "5", "-f", "mjpeg", "pipe:1")
	}
	return args
}

func configureProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
	}
}

func terminateProcessGroupOnly(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func killProcessGroupOnly(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func terminateProcess(cmd *exec.Cmd, done <-chan error) {
	if cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()

	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(1500 * time.Millisecond):
	}
}
