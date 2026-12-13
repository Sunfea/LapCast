package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	// SessionCookieName is the HTTP cookie used to authenticate browser requests.
	SessionCookieName = "sm_session"
	// MaxFailedAttempts is the number of wrong PIN attempts before lockout.
	MaxFailedAttempts = 5
	// DefaultLockoutDuration is how long an IP is locked out after MaxFailedAttempts.
	DefaultLockoutDuration = 60 * time.Second
)

var (
	// ErrInvalidPIN indicates a wrong PIN was submitted.
	ErrInvalidPIN = errors.New("invalid PIN")
	// ErrLockedOut indicates the client IP is temporarily rate-limited.
	ErrLockedOut = errors.New("too many failed attempts; temporarily locked out")
)

type rateEntry struct {
	failures    int
	lockedUntil time.Time
}

// Manager handles 4-digit PIN authentication, session tokens, and per-IP rate limiting.
type Manager struct {
	pin             string
	token           string
	lockoutDuration time.Duration

	mu      sync.Mutex
	clients map[string]*rateEntry
}

// NewManager creates a Manager with a cryptographically random 4-digit PIN and session token.
func NewManager() (*Manager, error) {
	pinNum, err := rand.Int(rand.Reader, big.NewInt(10000))
	if err != nil {
		return nil, fmt.Errorf("generate PIN: %w", err)
	}

	tokBytes := make([]byte, 16)
	if _, err := rand.Read(tokBytes); err != nil {
		return nil, fmt.Errorf("generate session token: %w", err)
	}

	return &Manager{
		pin:             fmt.Sprintf("%04d", pinNum.Int64()),
		token:           hex.EncodeToString(tokBytes),
		lockoutDuration: DefaultLockoutDuration,
		clients:         make(map[string]*rateEntry),
	}, nil
}

// PIN returns the generated 4-digit PIN.
func (m *Manager) PIN() string {
	return m.pin
}

// Token returns the generated random session token.
func (m *Manager) Token() string {
	return m.token
}

// ValidateRequest checks if the HTTP request carries a valid session cookie or ?token= query param.
func (m *Manager) ValidateRequest(r *http.Request) bool {
	if q := r.URL.Query().Get("token"); q != "" {
		if subtle.ConstantTimeCompare([]byte(q), []byte(m.token)) == 1 {
			return true
		}
	}
	if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(m.token)) == 1 {
			return true
		}
	}
	return false
}

// VerifyPIN validates candidatePIN for clientIP with per-IP rate limiting.
// After MaxFailedAttempts wrong tries, subsequent attempts return ErrLockedOut.
func (m *Manager) VerifyPIN(clientIP, candidatePIN string) error {
	now := time.Now()

	m.mu.Lock()
	defer m.mu.Unlock()

	entry, ok := m.clients[clientIP]
	if ok && !entry.lockedUntil.IsZero() {
		if now.Before(entry.lockedUntil) {
			return ErrLockedOut
		}
		// Lockout expired; reset counter.
		entry.failures = 0
		entry.lockedUntil = time.Time{}
	}

	if subtle.ConstantTimeCompare([]byte(candidatePIN), []byte(m.pin)) == 1 {
		delete(m.clients, clientIP)
		return nil
	}

	if !ok {
		entry = &rateEntry{}
		m.clients[clientIP] = entry
	}
	entry.failures++
	if entry.failures >= MaxFailedAttempts {
		entry.lockedUntil = now.Add(m.lockoutDuration)
	}
	return ErrInvalidPIN
}

// ClientIP extracts the remote IP address (without port) from an HTTP request.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
