//go:build linux

package capture

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"github.com/Sunfea/lapcast/internal/config"
	"github.com/Sunfea/lapcast/internal/input"
)

type platformState struct {
	wayland *waylandPortalSession
}

func (p *platformState) inputController() input.Controller {
	if p.wayland != nil {
		return p.wayland.inputCtrl
	}
	return nil
}

func (p *platformState) close() {
	if p.wayland != nil {
		p.wayland.close()
		p.wayland = nil
	}
}

// ResolveSource resolves "auto" to "wayland" when running under a Wayland
// session, or "x11" otherwise.
func ResolveSource(source string) string {
	if source != "auto" {
		return source
	}
	if os.Getenv("XDG_SESSION_TYPE") == "wayland" || os.Getenv("WAYLAND_DISPLAY") != "" {
		return "wayland"
	}
	return "x11"
}

func (m *Manager) buildPipeline(cfg config.State, encoder string) (*runningPipeline, error) {
	resolved := ResolveSource(cfg.Source)

	if resolved == "wayland" {
		if m.gstPath == "" {
			return nil, fmt.Errorf("gst-launch-1.0 not found in PATH (required for Wayland capture)")
		}
		if m.platform.wayland == nil || m.platform.wayland.cursor != cfg.Cursor || m.platform.wayland.control != cfg.ControlEnabled {
			m.platform.close()
			sess, err := openWaylandPortalSession(cfg.Cursor, cfg.ControlEnabled)
			if err != nil {
				return nil, err
			}
			m.platform.wayland = sess
		}

		if cfg.Mode == "mjpeg" {
			gstCmd := buildWaylandMJPEGCommand(m.gstPath, cfg, m.platform.wayland)
			gstCmd.Stderr = os.Stderr
			stdout, err := gstCmd.StdoutPipe()
			if err != nil {
				return nil, fmt.Errorf("gst stdout pipe: %w", err)
			}
			return &runningPipeline{
				cmds:   []*exec.Cmd{gstCmd},
				stdout: stdout,
			}, nil
		}

		// WebRTC H.264 mode on Wayland: pipe GStreamer I420 rawvideo into FFmpeg H.264 encoder.
		if m.ffmpegPath == "" {
			return nil, fmt.Errorf("ffmpeg not found in PATH (required for H.264 encoding)")
		}

		pr, pw, err := os.Pipe()
		if err != nil {
			return nil, fmt.Errorf("create pipe between gst and ffmpeg: %w", err)
		}

		gstCmd := buildWaylandRawCommand(m.gstPath, cfg, m.platform.wayland)
		gstCmd.Stdout = pw
		gstCmd.Stderr = os.Stderr

		ffmpegArgs := buildRawToH264Args(encoder, cfg)
		ffmpegCmd := exec.Command(m.ffmpegPath, ffmpegArgs...)
		ffmpegCmd.Stdin = pr
		ffmpegCmd.Stderr = os.Stderr
		stdout, err := ffmpegCmd.StdoutPipe()
		if err != nil {
			_ = pr.Close()
			_ = pw.Close()
			return nil, fmt.Errorf("ffmpeg stdout pipe: %w", err)
		}

		return &runningPipeline{
			cmds:    []*exec.Cmd{gstCmd, ffmpegCmd},
			stdout:  stdout,
			closers: []io.Closer{pw, pr},
		}, nil
	}

	if m.ffmpegPath == "" {
		return nil, fmt.Errorf("ffmpeg not found in PATH")
	}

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

func buildRawToH264Args(encoder string, cfg config.State) []string {
	args := []string{"-hide_banner", "-loglevel", "error"}
	args = append(args, H264InputArgs(encoder)...)
	args = append(args,
		"-f", "rawvideo",
		"-pix_fmt", "yuv420p",
		"-s", fmt.Sprintf("%dx%d", cfg.ScaleWidth(), cfg.ScaleHeight()),
		"-r", strconv.Itoa(cfg.FPS),
		"-i", "pipe:0",
	)
	if encoder == "h264_vaapi" {
		args = append(args, "-vf", H264FilterAppend(encoder))
	}
	args = append(args, H264OutputArgs(encoder, cfg)...)
	return args
}

func buildFFmpegArgs(source string, cfg config.State, encoder string) []string {
	fpsStr := strconv.Itoa(cfg.FPS)
	scaleW := cfg.ScaleWidth()
	scaleH := cfg.ScaleHeight()

	var args []string
	args = append(args, "-hide_banner", "-loglevel", "error")
	if cfg.Mode == "webrtc" {
		args = append(args, H264InputArgs(encoder)...)
	}

	switch source {
	case "x11":
		display := os.Getenv("DISPLAY")
		if display == "" {
			display = ":0"
		}
		drawMouse := "0"
		if cfg.Cursor {
			drawMouse = "1"
		}
		args = append(args,
			"-f", "x11grab",
			"-draw_mouse", drawMouse,
			"-framerate", fpsStr,
			"-i", display,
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
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminateProcessGroupOnly(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
}

func killProcessGroupOnly(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

func terminateProcess(cmd *exec.Cmd, done <-chan error) {
	if cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGTERM)

	if done == nil {
		return
	}
	select {
	case <-done:
		return
	case <-time.After(1 * time.Second):
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		}
	}
}
