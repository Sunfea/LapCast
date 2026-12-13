package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"time"

	"github.com/Sunfea/lapcast/internal/auth"
	"github.com/Sunfea/lapcast/internal/capture"
	"github.com/Sunfea/lapcast/internal/config"
	"github.com/Sunfea/lapcast/internal/stream"
	"github.com/Sunfea/lapcast/web"
)

// Server serves the embedded Web UI, auth endpoints, global controls,
// WebRTC signaling, and fallback MJPEG stream.
type Server struct {
	cfg       *config.Config
	auth      *auth.Manager
	hub       *stream.Hub
	webrtcHub *stream.WebRTCHub
	capture   *capture.Manager
	audio     *capture.AudioManager
	httpSrv   *http.Server
	static    http.Handler
}

// New creates a configured Server ready to listen on 0.0.0.0:<port>.
func New(
	cfg *config.Config,
	authMgr *auth.Manager,
	hub *stream.Hub,
	webrtcHub *stream.WebRTCHub,
	capMgr *capture.Manager,
	audioMgr *capture.AudioManager,
) (*Server, error) {
	staticSub, err := fs.Sub(web.StaticFiles, "static")
	if err != nil {
		return nil, fmt.Errorf("embed static fs: %w", err)
	}

	s := &Server{
		cfg:       cfg,
		auth:      authMgr,
		hub:       hub,
		webrtcHub: webrtcHub,
		capture:   capMgr,
		audio:     audioMgr,
		static:    http.FileServer(http.FS(staticSub)),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.Handle("/static/", http.StripPrefix("/static/", s.static))
	mux.HandleFunc("/api/login", s.handleLogin)
	mux.HandleFunc("/api/status", s.requireAuth(s.handleStatus))
	mux.HandleFunc("/api/controls", s.requireAuth(s.handleControls))
	mux.HandleFunc("/api/webrtc/offer", s.requireAuth(s.handleWebRTCOffer))
	mux.HandleFunc("/stream", s.requireAuth(s.handleStream))

	snap := cfg.Snapshot()
	s.httpSrv = &http.Server{
		Addr:              fmt.Sprintf("0.0.0.0:%d", snap.Port),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	return s, nil
}

// ListenAndServe binds 0.0.0.0:<port> and serves HTTP (or HTTPS if tlsCfg is non-nil).
func (s *Server) ListenAndServe(tlsCfg *tls.Config) error {
	ln, err := net.Listen("tcp", s.httpSrv.Addr)
	if err != nil {
		return err
	}
	if tlsCfg != nil {
		ln = tls.NewListener(ln, tlsCfg)
	}
	err = s.httpSrv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown gracefully stops the HTTP server within the provided context deadline.
func (s *Server) Shutdown(ctx context.Context) error {
	if err := s.httpSrv.Shutdown(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return s.httpSrv.Close()
	}
	return nil
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.auth.ValidateRequest(r) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *Server) setSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    s.auth.Token(),
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	if r.URL.Query().Get("token") != "" && s.auth.ValidateRequest(r) {
		s.setSessionCookie(w)
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	data, err := web.StaticFiles.ReadFile("static/index.html")
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		PIN string `json:"pin"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	err := s.auth.VerifyPIN(auth.ClientIP(r), req.PIN)
	if err != nil {
		if errors.Is(err, auth.ErrLockedOut) {
			w.Header().Set("Retry-After", "60")
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}

	s.setSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleWebRTCOffer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		SDP string `json:"sdp"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil || req.SDP == "" {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	answerSDP, err := s.webrtcHub.HandleOffer(r.Context(), req.SDP)
	if err != nil {
		if errors.Is(err, stream.ErrHubFull) {
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "max WebRTC peers reached"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"sdp": answerSDP})
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	ch, unsubscribe, err := s.hub.Subscribe()
	if err != nil {
		if errors.Is(err, stream.ErrHubFull) {
			http.Error(w, "Too Many Requests: stream client limit reached", http.StatusTooManyRequests)
			return
		}
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer unsubscribe()

	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	w.Header().Set("Pragma", "no-cache")

	flusher, _ := w.(http.Flusher)

	for {
		select {
		case <-r.Context().Done():
			return
		case frame, ok := <-ch:
			if !ok {
				return
			}
			header := fmt.Sprintf("--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(frame))
			if _, err := w.Write([]byte(header)); err != nil {
				return
			}
			if _, err := w.Write(frame); err != nil {
				return
			}
			if _, err := w.Write([]byte("\r\n")); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
