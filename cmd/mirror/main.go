package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/Sunfea/lapcast/internal/auth"
	"github.com/Sunfea/lapcast/internal/capture"
	"github.com/Sunfea/lapcast/internal/config"
	"github.com/Sunfea/lapcast/internal/doctor"
	"github.com/Sunfea/lapcast/internal/network"
	"github.com/Sunfea/lapcast/internal/server"
	"github.com/Sunfea/lapcast/internal/stream"
)

const maxClients = 2

func main() {
	port := flag.Int("port", 8899, "HTTP/HTTPS server port")
	fps := flag.Int("fps", 30, "Target frames per second (15, 30, 60)")
	res := flag.String("res", "720p", "Target resolution (720p, 1080p)")
	source := flag.String("source", "auto", "Video source (auto, wayland, x11, test, ddagrab, gdigrab)")
	mode := flag.String("mode", "webrtc", "Streaming transport mode (webrtc, mjpeg)")
	bitrate := flag.String("bitrate", "auto", "H.264 bitrate preset (auto, low, medium, high)")
	cursor := flag.Bool("cursor", true, "Capture mouse cursor")
	audio := flag.Bool("audio", true, "Capture system audio (webrtc mode only)")
	control := flag.Bool("control", false, "Enable remote mouse & keyboard control (WebRTC DataChannel)")
	useHTTPS := flag.Bool("https", false, "Serve over self-signed HTTPS")
	runDoctor := flag.Bool("doctor", false, "Run system diagnostics and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "LapCast — Zero-install local screen mirroring (WebRTC H.264 + Opus + Remote Control)\n\nUsage:\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *runDoctor {
		if err := doctor.Run(os.Stdout); err != nil {
			log.Fatalf("doctor failed: %v", err)
		}
		return
	}

	audioEnabled := *audio && *mode == "webrtc"
	controlEnabled := *control && *mode == "webrtc"

	cfg, err := config.New(config.State{
		Port:           *port,
		FPS:            *fps,
		Resolution:     *res,
		Source:         *source,
		Mode:           *mode,
		Bitrate:        *bitrate,
		Cursor:         *cursor,
		Audio:          audioEnabled,
		Paused:         false,
		HTTPS:          *useHTTPS,
		ControlEnabled: controlEnabled,
	})
	if err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}

	resolvedSource := capture.ResolveSource(*source)
	ffmpegPath, _ := exec.LookPath("ffmpeg")
	gstPath, _ := exec.LookPath("gst-launch-1.0")

	if resolvedSource == "wayland" {
		if gstPath == "" {
			log.Fatal("gst-launch-1.0 not found in PATH (required for Wayland capture)")
		}
		if *mode == "webrtc" && ffmpegPath == "" {
			log.Fatal("ffmpeg not found in PATH (required for H.264 encoding in WebRTC mode)")
		}
	} else if ffmpegPath == "" {
		log.Fatal("ffmpeg not found in PATH")
	}

	authMgr, err := auth.NewManager()
	if err != nil {
		log.Fatalf("failed to initialize auth: %v", err)
	}

	mjpegHub := stream.NewHub(maxClients)
	webrtcHub, err := stream.NewWebRTCHub(maxClients, audioEnabled, controlEnabled)
	if err != nil {
		log.Fatalf("failed to initialize WebRTC hub: %v", err)
	}

	capMgr := capture.NewManager(ffmpegPath, gstPath, mjpegHub, webrtcHub)
	if controlEnabled {
		webrtcHub.SetInputController(capMgr.InputController())
	}
	audioMgr := capture.NewAudioManager(ffmpegPath, webrtcHub)

	srv, err := server.New(cfg, authMgr, mjpegHub, webrtcHub, capMgr, audioMgr)
	if err != nil {
		log.Fatalf("failed to initialize server: %v", err)
	}

	ifaces, err := network.ActiveIPv4()
	if err != nil {
		log.Printf("warning: could not enumerate network interfaces: %v", err)
	}

	var tlsCfg *tls.Config
	scheme := "http"
	if *useHTTPS {
		tlsCfg, err = server.GenerateSelfSignedTLS(ifaces)
		if err != nil {
			log.Fatalf("failed to generate self-signed TLS cert: %v", err)
		}
		scheme = "https"
	}

	snap := cfg.Snapshot()
	if err := capMgr.Start(snap); err != nil {
		capMgr.Close()
		webrtcHub.Close()
		log.Fatalf("failed to start capture (%s): %v", resolvedSource, err)
	}

	if audioEnabled {
		if err := audioMgr.Start(snap); err != nil {
			log.Printf("warning: system audio disabled (%v); continuing with video only", err)
		}
	}

	srvErr := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(tlsCfg); err != nil {
			srvErr <- err
		}
		close(srvErr)
	}()

	network.PrintConnectionInfo(os.Stdout, scheme, *port, authMgr.PIN(), authMgr.Token(), ifaces)
	if controlEnabled {
		fmt.Println("Remote control ENABLED (--control): max 1 active controller at a time.")
	} else if *control && *mode != "webrtc" {
		fmt.Println("Note: --control requires --mode=webrtc; remote control is disabled in mjpeg mode.")
	}
	if *useHTTPS {
		fmt.Println("HTTPS note: accept the self-signed certificate warning in your mobile browser to proceed.")
	}
	fmt.Printf("Firewall hint: if your phone cannot connect, allow port %d/tcp (e.g. `sudo ufw allow %d/tcp`).\n\n", *port, *port)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	select {
	case <-ctx.Done():
		log.Println("shutting down...")
	case err := <-srvErr:
		if err != nil {
			log.Printf("server error: %v", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	audioMgr.Stop()
	webrtcHub.Close()
	capMgr.Close()
	log.Println("shutdown complete")
}
