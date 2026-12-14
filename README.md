# LapCast

[![Go Version](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Release](https://img.shields.io/badge/release-v2.0.0--beta-blue)](https://github.com/Sunfea/lapcast/releases)
[![Platform](https://img.shields.io/badge/platform-Linux%20%7C%20Windows-lightgrey)](#platform-support)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

**Zero-install laptop-to-phone screen mirroring over local Wi-Fi, Hotspot, or USB Tethering — built with Go and Pion WebRTC.**

Stream low-latency H.264 video, system audio, and remote touchpad/keyboard control directly to any mobile browser. No phone app, no cloud servers, and no `sudo` required.

<!--
Add a screenshot or GIF of LapCast running on your laptop + phone here:
![LapCast Demo](docs/demo.png)
-->

---

## Features

- **Zero-Install Mobile Viewer:** Open the local URL or scan the terminal QR code in Android Chrome or iOS Safari.
- **Hardware-Accelerated H.264:** Automatically probes GPU encoders (`h264_vaapi`, `h264_nvenc`, `h264_qsv`, `h264_amf`) with seamless fallback to `libx264` and an optional MJPEG mode (`--mode=mjpeg`).
- **Live System Audio:** Streams 48 kHz stereo Opus audio over WebRTC with an in-browser **Audio ON/OFF** toggle.
- **Remote Touchpad & Keyboard:** Control your laptop from your phone over a WebRTC DataChannel (opt-in via `--control`).
- **Wayland Native (User-Space):** Uses XDG Desktop Portals (`ScreenCast` + `RemoteDesktop`) and PipeWire — no root access, `/dev/uinput`, or `xdotool`.
- **Built-in Security:** Random 4-digit PIN + session token per run, per-IP rate limiting, max 2 viewers, max 1 active remote controller, and optional self-signed HTTPS (`--https`).
- **Mobile-First UI:** Fullscreen mode, Wake Lock (keeps screen awake), Pause/Resume, and live Resolution, FPS, Bitrate, and Cursor toggles.

---

## Platform Support

| Platform | Video Capture | System Audio | Remote Control |
| :--- | :---: | :---: | :---: |
| **Linux (Wayland)** | ✅ PipeWire + Portal | ✅ PipeWire / PulseAudio (`wpctl`) | ✅ XDG RemoteDesktop Portal |
| **Linux (X11)** | ✅ `x11grab` | ✅ PipeWire / PulseAudio | 🚧 Planned |
| **Windows** | ✅ `ddagrab` / `gdigrab` | 🚧 Planned (`v2.0-rc`) | 🚧 Planned (`v2.0-rc`) |

---

## Requirements

- **Go** `1.22+`
- **FFmpeg** available in `PATH` (with H.264, `libopus`, and `pulse` support on Linux)
- **Linux Wayland:**
  - `gst-launch-1.0` with `pipewiresrc` (and `jpegenc` if using `--mode=mjpeg`)
  - `wpctl` (WirePlumber) for automatic system audio monitor detection

---

## Build & Quick Start

### 1. Clone & Build

**Linux:**
```bash
git clone [https://github.com/Sunfea/lapcast.git](https://github.com/Sunfea/lapcast.git)
cd lapcast
mkdir -p ~/.local/bin
go build -ldflags="-s -w" -o ~/.local/bin/lapcast ./cmd/mirror
```
> **Note:** Make sure `~/.local/bin` is in your `PATH` (or run `./lapcast` directly if you build into the current directory).

**Windows (PowerShell):**
```powershell
git clone [https://github.com/Sunfea/lapcast.git](https://github.com/Sunfea/lapcast.git)
cd lapcast
go build -ldflags="-s -w" -o lapcast.exe ./cmd/mirror
```

### 2. Check Dependencies

```bash
lapcast --doctor
```

### 3. Start Mirroring & Connect Your Phone

```bash
lapcast --port=8899
```

1. Approve the **Share Screen** dialog on your laptop (Linux Wayland).
2. Scan the **QR code** printed in your terminal using your phone, or open the local URL and enter the **4-digit PIN**.

### Common Modes

```bash
# Enable remote mouse & keyboard control (off by default)
lapcast --port=8899 --control

# Serve over in-memory self-signed HTTPS
lapcast --port=8899 --https

# Disable system audio capture
lapcast --port=8899 --audio=false

# Use MJPEG fallback mode instead of WebRTC
lapcast --port=8899 --mode=mjpeg
```

---

## CLI Flags

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--port` | `8899` | HTTP/HTTPS server port (`0.0.0.0:<port>`) |
| `--fps` | `30` | Target frame rate (`15`, `30`, `60`) |
| `--res` | `720p` | Target resolution (`720p`, `1080p`) |
| `--source` | `auto` | Capture source (`auto`, `wayland`, `x11`, `test`, `ddagrab`, `gdigrab`) |
| `--mode` | `webrtc` | Transport mode (`webrtc`, `mjpeg`) |
| `--bitrate` | `auto` | H.264 bitrate preset (`auto`, `low`, `medium`, `high`) |
| `--cursor` | `true` | Include mouse cursor in stream |
| `--audio` | `true` | Stream system audio (`webrtc` mode only) |
| `--control` | `false` | Enable remote mouse & keyboard control |
| `--https` | `false` | Serve over in-memory self-signed HTTPS |
| `--doctor` | `false` | Run environment diagnostics and exit |

---

## Mobile Controls

When launched with `--control`, open the **Controls** bar in the mobile browser:

- **Touchpad (`Touchpad: ON/OFF`):**
  - **1-finger drag:** Move cursor
  - **1-finger tap:** Left click
  - **2-finger tap:** Right click
  - **2-finger vertical drag:** Scroll up / down
- **Keyboard:** Opens the phone's native soft keyboard along with a quick-key bar (`Esc`, `Tab`, `Ctrl+C`, `Ctrl+V`, `Enter`).

---

## How It Works

1. **Capture & Encode:** On Linux Wayland, LapCast opens a user-space XDG `ScreenCast` (and optionally `RemoteDesktop`) D-Bus portal session, pulls frames via `gst-launch-1.0` (`pipewiresrc`), and pipes them into `ffmpeg` for hardware-accelerated H.264 encoding.
2. **Audio Pipeline:** Resolves the default PipeWire sink via `wpctl inspect @DEFAULT_AUDIO_SINK@`, captures its `.monitor` stream with `ffmpeg`, and encodes low-delay 20ms Ogg Opus packets.
3. **Transport:** Streams H.264 video, Opus audio, and JSON input events over a single [Pion WebRTC](https://github.com/pion/webrtc) peer connection directly to the embedded mobile web client.

---

## Firewall & Troubleshooting

### Phone Cannot Connect
Ensure your laptop and phone are on the same network (Wi-Fi, Hotspot, or USB Tethering) and allow the configured TCP port (`8899` by default):

- **Ubuntu / Debian (`ufw`):**
  ```bash
  sudo ufw allow 8899/tcp
  ```
- **Windows (PowerShell as Administrator):**
  ```powershell
  New-NetFirewallRule -DisplayName "LapCast" -Direction Inbound -Protocol TCP -LocalPort 8899 -Action Allow
  ```

### Common Issues
- **No sound on phone:** Mobile browsers mute WebRTC video by default. Tap **Audio ON** in the mobile UI to unmute and start playback.
- **Share Screen popup reappears when toggling Cursor (Wayland):** Wayland locks `cursor_mode` per portal session, so toggling the cursor cleanly reopens the portal session once. Resolution, FPS, and Bitrate changes reuse the existing session without a popup.
- **Browser warning with `--https`:** Because the TLS certificate is self-signed in memory, tap **Advanced → Proceed** in your mobile browser to continue.

---

## License

[MIT](LICENSE) © 2026 Suraj Sondhiya