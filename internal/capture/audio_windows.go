//go:build windows

package capture

import "os/exec"

func buildAudioCommand(ffmpegPath string) (*exec.Cmd, error) {
	return nil, ErrAudioUnsupported
}
