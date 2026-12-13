package doctor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/Sunfea/lapcast/internal/capture"
	"github.com/Sunfea/lapcast/internal/network"
)

// Run performs self-diagnostics (OS/arch, session type, FFmpeg path/version,
// hardware encoders, audio readiness, Wayland GStreamer plugins, and active
// local IPv4 interfaces) within a 3-second budget.
func Run(w io.Writer) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	fmt.Fprintln(w, "=== LapCast --doctor ===")
	fmt.Fprintf(w, "OS / Arch:      %s/%s\n", runtime.GOOS, runtime.GOARCH)

	session := os.Getenv("XDG_SESSION_TYPE")
	if session == "" {
		session = "unknown"
	}
	display := os.Getenv("DISPLAY")
	waylandDisplay := os.Getenv("WAYLAND_DISPLAY")
	fmt.Fprintf(w, "Session Type:   %s (DISPLAY=%q, WAYLAND_DISPLAY=%q)\n", session, display, waylandDisplay)

	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		fmt.Fprintf(w, "FFmpeg:         NOT FOUND in PATH (%v)\n", err)
	} else {
		fmt.Fprintf(w, "FFmpeg Path:    %s\n", ffmpegPath)
		fmt.Fprintf(w, "FFmpeg Version: %s\n", probeFFmpegVersion(ctx, ffmpegPath))

		encoders := capture.DetectEncoders(ctx, ffmpegPath)
		fmt.Fprintln(w, "Encoders:")
		preferred := "none"
		for _, enc := range encoders {
			status := "unavailable"
			if enc.Available {
				status = "available"
				if preferred == "none" {
					preferred = enc.Name
				}
			}
			fmt.Fprintf(w, "  %-20s %s\n", enc.Label+":", status)
		}
		fmt.Fprintf(w, "Preferred H264: %s\n", preferred)

		printAudioChecks(ctx, w, ffmpegPath)
	}

	if runtime.GOOS == "linux" {
		printWaylandChecks(ctx, w)
	}

	fmt.Fprintln(w, "Usable Local IPv4 Interfaces:")
	ifaces, err := network.ActiveIPv4()
	if err != nil {
		fmt.Fprintf(w, "  error detecting interfaces: %v\n", err)
	} else if len(ifaces) == 0 {
		fmt.Fprintln(w, "  (none found)")
	} else {
		for _, iface := range ifaces {
			fmt.Fprintf(w, "  %-12s %s\n", iface.Name, iface.IP)
		}
	}

	return nil
}

func printAudioChecks(ctx context.Context, w io.Writer, ffmpegPath string) {
	devicesOut := probeFFmpegCommand(ctx, ffmpegPath, "-hide_banner", "-devices")
	encodersOut := probeFFmpegCommand(ctx, ffmpegPath, "-hide_banner", "-encoders")

	hasPulse := strings.Contains(devicesOut, "pulse")
	hasOpus := strings.Contains(encodersOut, "libopus")

	pulseStatus := "unavailable"
	if hasPulse {
		pulseStatus = "available"
	}
	opusStatus := "unavailable"
	if hasOpus {
		opusStatus = "available"
	}
	readiness := "unavailable"
	if hasPulse && hasOpus {
		readiness = "ready"
	}

	fmt.Fprintln(w, "Audio (PulseAudio + Opus):")
	fmt.Fprintf(w, "  %-20s %s\n", "pulse input:", pulseStatus)
	fmt.Fprintf(w, "  %-20s %s\n", "libopus encoder:", opusStatus)
	fmt.Fprintf(w, "  %-20s %s\n", "status:", readiness)
}

func printWaylandChecks(ctx context.Context, w io.Writer) {
	fmt.Fprintln(w, "Wayland (GStreamer / PipeWire):")
	gstPath, err := exec.LookPath("gst-launch-1.0")
	if err != nil {
		fmt.Fprintf(w, "  gst-launch-1.0:      NOT FOUND in PATH (%v)\n", err)
	} else {
		fmt.Fprintf(w, "  gst-launch-1.0:      %s\n", gstPath)
	}

	inspectPath, err := exec.LookPath("gst-inspect-1.0")
	if err != nil {
		fmt.Fprintln(w, "  gst-inspect-1.0:     NOT FOUND in PATH")
		return
	}

	for _, plugin := range []string{"pipewiresrc", "jpegenc"} {
		status := "missing"
		if exec.CommandContext(ctx, inspectPath, plugin).Run() == nil {
			status = "available"
		}
		fmt.Fprintf(w, "  %-20s %s\n", plugin+":", status)
	}
}

func probeFFmpegVersion(ctx context.Context, ffmpegPath string) string {
	cmd := exec.CommandContext(ctx, ffmpegPath, "-version")
	out, err := cmd.Output()
	if err != nil {
		return fmt.Sprintf("error (%v)", err)
	}
	line, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(line)
}

func probeFFmpegCommand(ctx context.Context, ffmpegPath string, args ...string) string {
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	_ = cmd.Run()
	return buf.String()
}
