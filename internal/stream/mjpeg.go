package stream

import (
	"io"
)

// MaxFrameSize caps a single JPEG frame at 5 MB to prevent unbounded memory growth
// on malformed or unclosed streams.
const MaxFrameSize = 5 * 1024 * 1024

// SplitMJPEG reads a continuous MJPEG byte stream from r, extracts complete JPEG
// frames bounded by SOI (0xFF 0xD8) and EOI (0xFF 0xD9), and invokes onFrame
// for each frame. Frames exceeding MaxFrameSize are discarded.
func SplitMJPEG(r io.Reader, onFrame func([]byte)) error {
	buf := make([]byte, 32*1024)
	frame := make([]byte, 0, 256*1024)
	inFrame := false
	prevFF := false

	for {
		n, err := r.Read(buf)
		if n > 0 {
			for _, b := range buf[:n] {
				if !inFrame {
					if prevFF && b == 0xD8 {
						inFrame = true
						frame = append(frame[:0], 0xFF, 0xD8)
						prevFF = false
					} else {
						prevFF = b == 0xFF
					}
					continue
				}

				frame = append(frame, b)
				if len(frame) > MaxFrameSize {
					inFrame = false
					frame = frame[:0]
					prevFF = b == 0xFF
					continue
				}

				if prevFF && b == 0xD9 {
					out := make([]byte, len(frame))
					copy(out, frame)
					onFrame(out)
					inFrame = false
					frame = frame[:0]
					prevFF = false
					continue
				}

				prevFF = b == 0xFF
			}
		}

		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}
