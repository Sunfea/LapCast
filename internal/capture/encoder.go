package capture

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/Sunfea/lapcast/internal/config"
)

// EncoderInfo describes an H.264 video encoder probed from FFmpeg.
type EncoderInfo struct {
	Name       string
	Label      string
	Available  bool
	IsHardware bool
}

var candidateEncoders = []EncoderInfo{
	{Name: "h264_nvenc", Label: "NVENC (NVIDIA)", IsHardware: true},
	{Name: "h264_qsv", Label: "QSV (Intel)", IsHardware: true},
	{Name: "h264_vaapi", Label: "VAAPI (Linux HW)", IsHardware: true},
	{Name: "h264_amf", Label: "AMF (AMD)", IsHardware: true},
	{Name: "libx264", Label: "libx264 (Software)", IsHardware: false},
}

// DetectEncoders probes ffmpeg -encoders for hardware encoders and the libx264 fallback.
func DetectEncoders(ctx context.Context, ffmpegPath string) []EncoderInfo {
	cmd := exec.CommandContext(ctx, ffmpegPath, "-hide_banner", "-encoders")
	var buf bytes.Buffer
	cmd.Stdout = &buf
	_ = cmd.Run()
	out := buf.String()

	results := make([]EncoderInfo, len(candidateEncoders))
	for i, enc := range candidateEncoders {
		enc.Available = strings.Contains(out, enc.Name)
		results[i] = enc
	}
	return results
}

// PreferredH264Encoder returns the highest-priority available H.264 encoder,
// preferring hardware encoders and falling back to libx264.
func PreferredH264Encoder(ctx context.Context, ffmpegPath string) string {
	for _, enc := range DetectEncoders(ctx, ffmpegPath) {
		if enc.Available {
			return enc.Name
		}
	}
	return "libx264"
}

// ProbeWorkingH264Encoder tests available H.264 encoders at runtime with a tiny
// synthetic frame and returns the first one that initializes cleanly, falling back to libx264.
func ProbeWorkingH264Encoder(ffmpegPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	for _, enc := range DetectEncoders(ctx, ffmpegPath) {
		if !enc.Available || !enc.IsHardware {
			continue
		}
		if testEncoderInit(ctx, ffmpegPath, enc.Name) {
			return enc.Name
		}
	}
	return "libx264"
}

func testEncoderInit(ctx context.Context, ffmpegPath, encoder string) bool {
	probeCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()

	args := []string{"-hide_banner", "-loglevel", "error"}
	if encoder == "h264_vaapi" {
		args = append(args, "-vaapi_device", "/dev/dri/renderD128")
	}
	args = append(args, "-f", "lavfi", "-i", "color=c=black:s=64x64:d=0.05")
	if encoder == "h264_vaapi" {
		args = append(args, "-vf", "format=nv12,hwupload")
	} else {
		args = append(args, "-pix_fmt", "yuv420p")
	}
	args = append(args, "-c:v", encoder)
	if encoder == "h264_vaapi" {
		args = append(args, "-rc_mode", "CQP", "-qp", "26")
	}
	args = append(args, "-f", "null", "-")

	return exec.CommandContext(probeCtx, ffmpegPath, args...).Run() == nil
}

// H264InputArgs returns any FFmpeg pre-input flags required by the selected encoder.
func H264InputArgs(encoder string) []string {
	if encoder == "h264_vaapi" {
		return []string{"-vaapi_device", "/dev/dri/renderD128"}
	}
	return nil
}

// H264FilterAppend returns the video filter suffix needed by the encoder (e.g. hwupload for VAAPI).
func H264FilterAppend(encoder string) string {
	if encoder == "h264_vaapi" {
		return "format=nv12,hwupload"
	}
	return "format=yuv420p"
}

// H264OutputArgs returns Annex-B H.264 encoder flags tuned for zero-latency mobile WebRTC.
func H264OutputArgs(encoder string, cfg config.State) []string {
	fpsStr := strconv.Itoa(cfg.FPS)
	kbps := fmt.Sprintf("%dk", cfg.TargetBitrateKbps())

	switch encoder {
	case "h264_nvenc":
		return []string{
			"-c:v", "h264_nvenc",
			"-preset", "p1",
			"-tune", "ull",
			"-profile:v", "baseline",
			"-g", fpsStr,
			"-bf", "0",
			"-b:v", kbps,
			"-maxrate", kbps,
			"-bufsize", kbps,
			"-f", "h264",
			"pipe:1",
		}
	case "h264_qsv":
		return []string{
			"-c:v", "h264_qsv",
			"-preset", "veryfast",
			"-profile:v", "baseline",
			"-g", fpsStr,
			"-bf", "0",
			"-b:v", kbps,
			"-maxrate", kbps,
			"-bufsize", kbps,
			"-f", "h264",
			"pipe:1",
		}
	case "h264_vaapi":
		return []string{
			"-c:v", "h264_vaapi",
			"-rc_mode", "CQP",
			"-qp", vaapiQP(cfg.Bitrate),
			"-profile:v", "constrained_baseline",
			"-g", fpsStr,
			"-bf", "0",
			"-f", "h264",
			"pipe:1",
		}
	case "h264_amf":
		return []string{
			"-c:v", "h264_amf",
			"-usage", "ultralowlatency",
			"-profile:v", "constrained_baseline",
			"-g", fpsStr,
			"-bf", "0",
			"-b:v", kbps,
			"-maxrate", kbps,
			"-bufsize", kbps,
			"-f", "h264",
			"pipe:1",
		}
	default: // "libx264"
		return []string{
			"-c:v", "libx264",
			"-preset", "ultrafast",
			"-tune", "zerolatency",
			"-profile:v", "baseline",
			"-level", "3.1",
			"-g", fpsStr,
			"-keyint_min", fpsStr,
			"-sc_threshold", "0",
			"-bf", "0",
			"-b:v", kbps,
			"-maxrate", kbps,
			"-bufsize", kbps,
			"-f", "h264",
			"pipe:1",
		}
	}
}

func vaapiQP(bitratePreset string) string {
	switch bitratePreset {
	case "high":
		return "22"
	case "low":
		return "30"
	default: // "medium", "auto"
		return "26"
	}
}
