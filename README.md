# LapCast

Zero-install laptop-to-phone screen mirroring over your local network (LAN, Mobile Hotspot, or USB Tethering) using Go and [Pion WebRTC](https://github.com/pion/webrtc) — delivering low-latency H.264 video, Opus system audio, and WebRTC DataChannel remote mouse & keyboard control directly to any mobile browser.

## Features

- **Zero-Install Mobile Client:** Open the URL or scan the terminal QR code (`?token=...`) in Android Chrome or iOS Safari — no phone app required.
- **Hardware-Accelerated H.264 WebRTC:** Auto-probes working hardware encoders (`h264_vaapi`, `h264_nvenc`, `h264_qsv`, `h264_amf`) with automatic runtime fallback to `libx264` (`-preset ultrafast -tune zerolatency`). Includes MJPEG (`/stream`) fallback via `--mode=mjpeg`.
- **System Audio Streaming:** Streams low-delay 48 kHz stereo Opus audio over WebRTC via PipeWire/PulseAudio monitor (`@DEFAULT_AUDIO_SINK@.monitor` resolved via `wpctl`) with an **Audio ON/OFF** toggle in the mobile UI.
- **Wayland Native (User-Space Only):** Uses XDG Desktop Portal (`ScreenCast` + `RemoteDesktop`) and PipeWire (`gst-launch-1.0` + `ffmpeg`) — no `sudo`, no `/dev/uinput`, no `xdotool`.
- **Security & Guardrails:** Random 4-digit PIN + session token on every run, per-IP rate limiting (HTTP `429` lockout after 5 failed attempts), max 2 simultaneous viewers, max 1 active remote controller (opt-in via `--control`), and optional in-memory self-signed HTTPS (`--https`).
- **Mobile-First Controls:** Fullscreen toggle, Browser Wake Lock API, Pause/Resume, Resolution (`720p`/`1080p`), FPS (`15`/`30`/`60`), Bitrate (`auto`/`low`/`medium`/`high`), Cursor ON/OFF, Touchpad, and Soft Keyboard.

## Requirements

- **Go** 1.22+
- **FFmpeg** in `PATH` (with `libx264` / hardware H.264, `libopus`, and `pulse` on Linux)
- **Linux Wayland:**
  - `gst-launch-1.0` with `pipewiresrc` (and `jpegenc` for `--mode=mjpeg`)
  - `wpctl` (WirePlumber) for automatic Linux system audio monitor detection

## Build & Quick Start

1. **Build the binary:**
   ```bash
   git clone https://github.com/Sunfea/lapcast.git
   cd lapcast
   go build -ldflags="-s -w" -o ~/.local/bin/lapcast ./cmd/mirror
   ```
2. **Verify environment dependencies (`--doctor`):**
   ```bash
   lapcast --doctor
   ```
3. **Start mirroring:**
   ```bash
   lapcast --port=8899
   ```
   - Enable remote mouse & keyboard control (off by default):
     ```bash
     lapcast --port=8899 --control
     ```
   - Enable self-signed HTTPS:
     ```bash
     lapcast --port=8899 --https
     ```
   - Disable system audio capture:
     ```bash
     lapcast --port=8899 --audio=false
     ```

## CLI Flags

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--port` | `8899` | HTTP/HTTPS server port (`0.0.0.0:<port>`) |
| `--fps` | `30` | Target FPS (`15`, `30`, `60`) |
| `--res` | `720p` | Target resolution (`720p`, `1080p`) |
| `--source` | `auto` | Capture source (`auto`, `wayland`, `x11`, `test`, `ddagrab`, `gdigrab`) |
| `--mode` | `webrtc` | Transport mode (`webrtc`, `mjpeg`) |
| `--bitrate` | `auto` | H.264 bitrate preset (`auto`, `low`, `medium`, `high`) |
| `--cursor` | `true` | Capture mouse cursor |
| `--audio` | `true` | Capture system audio (`webrtc` mode only) |
| `--control` | `false` | Enable remote mouse & keyboard control over WebRTC DataChannel |
| `--https` | `false` | Serve over in-memory self-signed HTTPS |
| `--doctor` | `false` | Run system diagnostics and exit |

## Mobile Controls

When `--control` is enabled, open the **Controls** bar on your phone:

- **Touchpad (`Touchpad: ON/OFF`):**
  - **1-finger drag:** Move mouse pointer
  - **1-finger tap:** Left click
  - **2-finger tap:** Right click
  - **2-finger vertical drag:** Scroll up/down
- **Keyboard:** Opens your phone's soft keyboard with a quick-key bar (`Esc`, `Tab`, `Ctrl+C`, `Ctrl+V`, `Enter`).

## First-Run Firewall Guide

If your phone cannot connect over Wi-Fi, Hotspot, or USB Tethering, allow the configured TCP port (`8899` by default):

- **Ubuntu / Debian (`ufw`):**
  ```bash
  sudo ufw allow 8899/tcp
  ```
- **Windows (PowerShell as Administrator):**
  ```powershell
  New-NetFirewallRule -DisplayName "LapCast" -Direction Inbound -Protocol TCP -LocalPort 8899 -Action Allow
  ```

## Known Limitations

- **Windows Audio & Remote Input:** Windows system audio capture and remote mouse/keyboard input are currently stubs (planned for `v2.0-rc`). Video capture (`ddagrab` / `gdigrab` / `test`) works on Windows.

## License

[MIT](LICENSE) © 2026 Suraj Sondhiya
