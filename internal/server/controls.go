package server

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/Sunfea/lapcast/internal/config"
)

type controlsPatch struct {
	Paused     *bool   `json:"paused"`
	Resolution *string `json:"resolution"`
	FPS        *int    `json:"fps"`
	Bitrate    *string `json:"bitrate"`
	Mode       *string `json:"mode"`
	Cursor     *bool   `json:"cursor"`
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Snapshot())
}

func (s *Server) handleControls(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	var patch controlsPatch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&patch); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	prev := s.cfg.Snapshot()
	next, err := s.cfg.Update(func(st *config.State) {
		if patch.Paused != nil {
			st.Paused = *patch.Paused
		}
		if patch.Resolution != nil {
			st.Resolution = *patch.Resolution
		}
		if patch.FPS != nil {
			st.FPS = *patch.FPS
		}
		if patch.Bitrate != nil {
			st.Bitrate = *patch.Bitrate
		}
		if patch.Mode != nil {
			st.Mode = *patch.Mode
		}
		if patch.Cursor != nil {
			st.Cursor = *patch.Cursor
		}
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if next.Paused {
		if !prev.Paused {
			s.capture.Stop()
			if s.audio != nil {
				s.audio.Stop()
			}
		}
		writeJSON(w, http.StatusOK, next)
		return
	}

	needsRestart := prev.Paused ||
		prev.Resolution != next.Resolution ||
		prev.FPS != next.FPS ||
		prev.Bitrate != next.Bitrate ||
		prev.Mode != next.Mode ||
		prev.Cursor != next.Cursor

	if needsRestart {
		if err := s.capture.Restart(next); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}

	if s.audio != nil && (prev.Paused || prev.Mode != next.Mode) {
		if err := s.audio.Start(next); err != nil {
			log.Printf("warning: audio capture unavailable (%v); continuing video-only", err)
		}
	}

	writeJSON(w, http.StatusOK, next)
}
