# **Phase 1: Product Requirements Document (PRD) — Screen Mirroring Tool (Option B Locked)**

# **1\. Product Overview & Objective**

Ek lightweight, open-source (MIT/Apache-2.0), aur local-first screen mirroring tool banana jo laptop/PC ki screen ko real-time mein phone ke browser par mirror kare. Phone par koi alag app install karne ki zaroorat nahi hogi.

# **2\. Architecture Decision (Option B Locked)**

* **Server & Control API:** Go (Golang) — single lightweight CLI binary, native goroutines, aur low RAM footprint.  
* **Capture & Encoding:** Local FFmpeg subprocess (system PATH se detect hoga, bundle nahi karenge taaki GPL licensing issue na aaye aur "No External Calls" rule maintain rahe). Pure Go JPEG encoding avoid ki jayegi.  
* **Streaming Transport:** MJPEG over HTTP sirf Spike/prototype aur fallback ke liye; primary production target **H.264 over WebRTC (Pion Go library, MIT licensed)** rahega.

# **3\. Scope (In-Scope vs. Out-of-Scope)**

## **In-Scope**

* **Real-Time Screen Mirroring:** Primary display ka live stream mobile browser mein.  
* **Zero-Install Mobile Client:** Local URL \+ terminal mein QR code (URL \+ random session token) scan karke instant connect. Optional mDNS (screen.local).  
* **Multi-Network Support:** Server 0.0.0.0:\<PORT\> par bind hoga — USB Tethering, Mobile Hotspot, aur Same Wi-Fi (LAN) teeno support honge.  
* **Stream Controls (Web UI):** Full-screen toggle, quality/FPS selector (720p default, 1080p toggle), pause/resume, aur **Cursor capture ON/OFF toggle**.  
* **Multi-Client Behavior:** v1 mein max 1–2 simultaneous clients; controls global rahenge.  
* **Mobile UX:** Android Chrome primary target; iOS Safari best-effort (Add to Home Screen PWA / CSS fake-fullscreen). Phone screen sleep rokne ke liye **Browser Wake Lock API**.  
* **Diagnostics & Onboarding:** \--doctor CLI command (FFmpeg presence, hardware encoders, X11 vs Wayland session, aur active interface IPs check karne ke liye) aur first-run firewall port-allow guide.

## **Out-of-Scope (Future v2.0+)**

* Phone se laptop ka remote mouse/keyboard control.  
* Audio streaming (v1 sirf video focus).  
* Internet/Cloud relay (strictly local network).

# **4\. Tech Stack & Capture Strategy**

| Component | Decision / Target | Details & Fallback |
| :---- | :---- | :---- |
| Backend Server | Go (Golang) | HTTP/WebSocket signaling, auth, process supervisor, aur Pion WebRTC. |
| Capture Engine (Windows) | FFmpeg (ddagrab / DXGI) | User-space desktop duplication; HiDPI scaling ke baad resize (720p/1080p). |
| Capture Engine (Ubuntu Linux) | X11: FFmpeg (x11grab) / Wayland: PipeWire \+ xdg-desktop-portal | X11 full support; Wayland portal-based (GStreamer pipewiresrc ya FFmpeg pipewiregrab if supported). |
| Video Encoding | Hardware Encoder \-\> Software Fallback | Auto-detect NVENC / QSV / VAAPI / AMF; fallback libx264 (-preset ultrafast \-tune zerolatency). |
| Transport Protocol | Spike: MJPEG over HTTP / Target: WebRTC H.264 (Pion) | Purane frames drop honge (no buffering queue) aur static screen par frame-change detection se idle CPU kam hoga. |
| Client Target | Android Chrome (Primary), iOS Safari (Best-effort) | Phone par hardware H.264 decoding \+ Wake Lock API. |

# **5\. Connectivity Modes**

* 

| Mode | Setup Flow | Expected Latency | Best Use Case |
| :---- | :---- | :---- | :---- |
| USB Tethering | Phone USB connect \+ Tethering ON | \~30ms – 70ms (Best case) | Coding, low-latency work |
| Mobile Hotspot | Phone hotspot ON \-\> Laptop connect | \~60ms – 120ms | Bina Wi-Fi router ke |
| Same Wi-Fi (LAN) | Laptop aur Phone same router par | \~50ms – 100ms | Ghar ya hostel Wi-Fi par |

# **6\. Performance Targets, Security & Acceptance Criteria**

## **Performance & Measurement**

* **Latency:** Target less than 100ms (best case, local network par). Measurement method: Laptop screen par millisecond timestamp overlay chala kar phone aur laptop ki ek saath photo lekar delta measure karna.  
* **Frame Rate & Resolution:** 30 FPS steady target; default 720p (1080p toggle), capture ke baad resize taaki HiDPI displays par bandwidth fixed rahe. Adaptive quality v1.1 mein add hogi.

## **Security & OS Safety**

* **Auth & Brute-Force Protection:** 4-digit PIN \+ random session token (QR mein), rate-limiting ke saath (5 galat attempts par temporary lockout).  
* **Transport Security:** v1 mein plain HTTP sniffing ek known limitation hai; v1.1 mein optional self-signed HTTPS add hoga.  
* **User-Space Only:** Koi root/kernel changes nahi; 100% local traffic, koi telemetry nahi.

## **Acceptance Criteria (Measurable Checks)**

* **Graceful Shutdown:** Ctrl+C press karne ke 2 seconds ke andar HTTP/WebRTC port release ho jaye aur FFmpeg/GStreamer subprocess cleanly terminate ho (zero orphan processes).  
* **Doctor Check:** \--doctor run karne par 3 seconds ke andar OS, display server, FFmpeg path, encoders, aur usable IPs ki clear report dikhe.  
* **Auth Lockout:** 5 galat PIN attempts ke baad 6th attempt HTTP 429 (Too Many Requests) return kare.  
* **Zero-Queue Streaming:** Slow network par latency accumulate hone ke bajay purane frames drop hon.

# **7\. Phased Delivery Plan**

1. **Spike (1–2 din):** Go server \+ FFmpeg pipe \+ MJPEG endpoint \+ timestamp overlay latency test.  
2. **v0.1 (Core MVP):** Windows \+ X11 support, PIN auth \+ lockout, QR code \+ IP list, pause/quality/cursor controls, \--doctor command.  
3. **v1.0 (Production Local):** Wayland (PipeWire portal), hardware encoder auto-detection, graceful shutdown verification, first-run firewall guide.  
4. **v1.1 (Low-Latency Upgrade):** WebRTC H.264 (Pion), adaptive quality/bitrate, multi-monitor selector, optional self-signed HTTPS.

# **Phase 2: Architecture aur File Structure — Screen Mirroring Tool (Option B)**

# **1\. High-Level Data Flow**

Poora pipeline ek **producer–broadcaster–consumer** model par chalega taaki slow network par latency jama na ho:

1. **OS Capture \+ Encode (Subprocess):** Go app system PATH se local ffmpeg (ya Linux Wayland par portal/GStreamer wrapper) launch karti hai. Video frames seedha stdout pipe se Go process mein aate hain.  
2. **Frame Parser & Broadcaster (internal/stream):** Ek dedicated goroutine stdout se complete JPEG frames (Spike/MJPEG) ya H.264 NAL units (v1.1/WebRTC) padhti hai aur unhe connected clients ko broadcast karti hai.  
3. **Zero-Queue Drop Policy:** Har client ke paas sirf **1-slot buffered channel** hota hai. Agar phone ka network slow hai aur pichla frame abhi send ho raha hai, toh naya frame aane par purana frame silently drop ho jata hai—is tarah delay accumulate nahi hota.  
4. **Transport Layer (internal/server):**  
   * **Spike / Fallback:** HTTP multipart/x-mixed-replace (MJPEG) endpoint.  
   * **Target (v1.1):** WebSocket signaling \+ **Pion WebRTC** UDP media track (H.264 hardware-decoded on phone).  
5. **Mobile Web Client (web/):** Go binary ke andar embed.FS se bundle hota hai—alag se static files deploy karne ki zaroorat nahi. Isme Fullscreen, Quality/FPS, Cursor toggle, aur **Wake Lock API** built-in rehta hai.

# **2\. Project Folder Structure (Standard Go Layout)**

```
screen-mirror/
├── cmd/
│   └── mirror/
│       └── main.go               # CLI flags (--port, --doctor, --mode), signal handling
├── internal/
│   ├── config/
│   │   └── config.go             # Runtime config (FPS, resolution, cursor, port, mode)
│   ├── doctor/
│   │   └── doctor.go             # --doctor check: FFmpeg, encoders, X11/Wayland, IPs
│   ├── network/
│   │   ├── interfaces.go         # Active Wi-Fi, Hotspot, USB Tethering IP detection
│   │   ├── qr.go                 # Terminal QR code generator (URL + session token)
│   │   └── mdns.go               # Optional screen.local discovery
│   ├── auth/
│   │   └── pin.go                # 4-digit PIN, session token, rate-limiter (5-try lockout)
│   ├── capture/
│   │   ├── capture.go            # Common Capturer interface + subprocess lifecycle
│   │   ├── capture_windows.go    # //go:build windows (ddagrab / DXGI args)
│   │   ├── capture_linux.go      # //go:build linux (X11 x11grab + Wayland portal router)
│   │   └── encoder.go            # Auto-detect NVENC / QSV / VAAPI / AMF -> libx264 fallback
│   ├── stream/
│   │   ├── hub.go                # Multi-client hub (max 1-2 clients) + latest-frame drop logic
│   │   ├── mjpeg.go              # MJPEG frame splitter (Spike & fallback)
│   │   └── webrtc.go             # Pion WebRTC H.264 track writer (v1.1 target)
│   └── server/
│       ├── http.go               # 0.0.0.0:PORT server, middleware, API routes
│       └── controls.go           # Global controls: pause/resume, quality, cursor toggle
├── web/
│   ├── embed.go                  # //go:embed static/*
│   └── static/
│       ├── index.html            # Mobile-first viewer UI (Android Chrome + iOS PWA meta)
│       ├── app.js                # Stream player, Wake Lock API, controls, WebRTC client
│       └── style.css             # Fullscreen + iOS fake-fullscreen CSS
├── go.mod
├── go.sum
├── LICENSE                       # MIT License
└── README.md                     # Setup + first-run firewall guide
```

# **3\. Module Responsibilities & Contracts**

| Module | Responsibility | Key Technical Detail |
| :---- | :---- | :---- |
| internal/capture | OS ke hisab se sahi capture command banana aur child process chalana | Go build tags (windows / linux) se OS-specific code clean rehta hai; HiDPI scaling ke baad target resolution (720p/1080p) par resize hota hai. |
| internal/stream | Subprocess output ko parse karke clients tak pahunchana | Non-blocking send \+ latest-frame overwrite; slow client kabhi capture loop ko block nahi kar sakta. |
| internal/auth | Local network security | Har run par random 4-digit PIN \+ QR token; IP-based rate limiter 5 galat attempts ke baad HTTP 429 return karta hai. |
| internal/doctor | Self-diagnostics | 3 seconds ke andar check karta hai ki ffmpeg PATH mein hai ya nahi, kaunse hardware encoders available hain, aur kaunse local IPs reachable hain. |
| internal/server | HTTP/WebSocket API aur Web UI serve karna | 0.0.0.0:PORT par bind hota hai taaki USB Tethering, Hotspot, aur LAN teeno bina restart ke chalein. |

# **4\. Critical Engineering Guardrails (Zero-Crash & OS Safety)**

* **Graceful Shutdown (under 2 sec):** main.go mein signal.NotifyContext (SIGINT, SIGTERM) use hoga. Ctrl+C dabate hi Go HTTP server shutdown karega aur FFmpeg subprocess ko cleanly terminate karega (Windows par Job Object / Linux par process group PGID kill) taaki koi orphan ffmpeg background mein na bache.  
* **Subprocess Restart on Settings Change:** Jab user Web UI se resolution (720p se 1080p) ya cursor toggle badlega, internal/capture cleanly purana FFmpeg pipe band karke naye arguments ke saath turant restart karega—connected browser ko page reload karne ki zaroorat nahi padegi.  
* **Decoupled Transport Interface:** internal/capture ko is baat se farq nahi padta ki aage MJPEG chal raha hai ya WebRTC; sirf output format flag change hota hai. Isse Spike se v1.1 (Pion WebRTC) par upgrade karna clean rehta hai.

# **v2.0 Scope — System Audio Streaming & Remote Control**

v2.0 ke do mukhya features — **System Audio Streaming** aur **Phone se Remote Mouse/Keyboard Control** — existing **Pion WebRTC** architecture mein bina kisi third-party relay ya sudo ke integrate honge.

# **1\. Feature 1: System Audio Streaming (WebRTC Opus)**

* **Pipeline (Ubuntu PipeWire/PulseAudio):** Laptop ka system audio default audio sink ke .monitor source se capture hoga (ffmpeg \-f pulse \-i @DEFAULT\_MONITOR@ ya PipeWire audio node) aur **Opus** (48 kHz, 20ms frames, low-latency) mein encode hoga.  
* **Transport:** Existing Pion RTCPeerConnection par video track ke saath ek doosra audio track (webrtc.MimeTypeOpus) add hoga — alag connection ya port ki zaroorat nahi.  
* **Mobile UX & Constraints:**  
  * Mobile browsers (Chrome/Safari) autoplay audio block karte hain, isliye stream **muted** start hogi aur UI mein ek **Audio ON/OFF** toggle rahega.  
  * **A/V Sync:** Video aur audio alag subprocesses se aane par slight drift ho sakta hai; dono ko ek hi ffmpeg pipeline ya synchronized timestamps se feed karna best rahega.  
  * **Windows Support:** WASAPI loopback capture ke through same Opus track par map ho sakta hai.

# **2\. Feature 2: Remote Mouse & Keyboard Control (DataChannel)**

* **Transport:** Existing WebRTC connection par ek **DataChannel (input)** open hoga, jisse mouse move, click, scroll, aur key events low overhead ke saath laptop tak pahunchenge.  
* **Ubuntu Wayland Constraint (User-Space Only):** Wayland par xdotool kaam nahi karta aur /dev/uinput ke liye sudo/root permissions lagti hain. User-space rule maintain rakhne ke liye **D-Bus org.freedesktop.portal.RemoteDesktop** portal use kiya jayega (bilkul v1.0 ke ScreenCast portal ki tarah), jisse startup par Ubuntu ek hi popup mein Screen Share \+ Remote Input permission maang lega.  
* **Mobile Controls UX:**  
  * **Touchpad Mode (Recommended):** Phone screen trackpad ki tarah behave karegi (1-finger drag \= cursor move, tap \= left click, 2-finger tap \= right click, 2-finger drag \= scroll).  
  * **Keyboard Input:** Ek hidden \<input\> trigger button jisse phone ka native keyboard khule aur typed text/shortcuts (Ctrl+C, Enter, Backspace) laptop par jayein.  
* **Security Guardrails:**  
  * Remote control **default OFF** rahega (sirf \--control CLI flag se enable hoga).  
  * Max **1 active controller** at a time (doosra client sirf view-only rahega).  
  * Laptop par Esc ya Ctrl+C dabate hi control session turant kill ho jaye.

# **3\. Recommended v2.0 Rollout Order**

| Milestone | Scope | Complexity | Key Risk / Guardrail |
| :---- | :---- | :---- | :---- |
| v2.0-alpha | System Audio (Opus over WebRTC \+ Mute/Unmute UI) | Low–Medium | Mobile autoplay block; A/V sync drift |
| v2.0-beta | Remote Mouse & Keyboard (DataChannel \+ Wayland RemoteDesktop portal) | Medium–High | Portal session combining (ScreenCast \+ RemoteDesktop); input security |
| v2.0-rc | Polish: Bidirectional Clipboard Sync (via DataChannel) \+ Windows Input (SendInput) | Low | Clipboard size cap & explicit paste confirmation |

* 