//go:build linux

package capture

import (
	"context"
	"log"
	"os/exec"
	"strings"
	"time"
)

func buildAudioCommand(ffmpegPath string) (*exec.Cmd, error) {
	monitorSource := resolveLinuxMonitorSource()
	log.Printf("system audio monitor source: %s", monitorSource)

	args := []string{
		"-hide_banner",
		"-loglevel", "error",
		"-f", "pulse",
		"-i", monitorSource,
		"-ac", "2",
		"-ar", "48000",
		"-c:a", "libopus",
		"-b:a", "96k",
		"-application", "lowdelay",
		"-frame_duration", "20",
		"-page_duration", "20000",
		"-flush_packets", "1",
		"-f", "ogg",
		"pipe:1",
	}
	return exec.Command(ffmpegPath, args...), nil
}

func resolveLinuxMonitorSource() string {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()

	if wpctlPath, err := exec.LookPath("wpctl"); err == nil {
		out, err := exec.CommandContext(ctx, wpctlPath, "inspect", "@DEFAULT_AUDIO_SINK@").Output()
		if err == nil {
			if nodeName := parseWpctlNodeName(string(out)); nodeName != "" {
				return nodeName + ".monitor"
			}
		}
	}

	if pactlPath, err := exec.LookPath("pactl"); err == nil {
		out, err := exec.CommandContext(ctx, pactlPath, "get-default-sink").Output()
		if err == nil {
			sink := strings.TrimSpace(string(out))
			if sink != "" {
				return sink + ".monitor"
			}
		}
	}

	return "@DEFAULT_MONITOR@"
}

func parseWpctlNodeName(output string) string {
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		// Lines look like: * node.name = "alsa_output.pci-0000_00_1f.3.analog-stereo"
		trimmed = strings.TrimPrefix(trimmed, "*")
		trimmed = strings.TrimSpace(trimmed)
		if strings.HasPrefix(trimmed, "node.name") {
			_, val, ok := strings.Cut(trimmed, "=")
			if !ok {
				continue
			}
			val = strings.TrimSpace(val)
			val = strings.Trim(val, `"`)
			if val != "" {
				return val
			}
		}
	}
	return ""
}
