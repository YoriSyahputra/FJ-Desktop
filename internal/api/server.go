package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
)

const DefaultAddr = "127.0.0.1:8787"

// Server menyediakan Local HTTP API untuk menerima laporan sensor browser
// dan mengelola daftar domain terblokir di Store.
type Server struct {
	store      *store.Store
	httpServer *http.Server
}

type blockRequest struct {
	Domain string `json:"domain"`
	Reason string `json:"reason"`
}

// NewServer membuat HTTP API server yang hanya di-bind ke alamat lokal (default 127.0.0.1:8787).
func NewServer(addr string, s *store.Store) (*Server, error) {
	if s == nil {
		return nil, errors.New("store tidak boleh nil")
	}
	if strings.TrimSpace(addr) == "" {
		addr = DefaultAddr
	}

	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if host != "127.0.0.1" && host != "::1" && host != "localhost" {
		return nil, errors.New("API server hanya boleh bind ke alamat loopback lokal")
	}

	srv := &Server{store: s}
	srv.httpServer = &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	return srv, nil
}

// Handler mengembalikan http.Handler dengan seluruh route API yang terdaftar.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/blacklist", s.handleBlacklist)
	mux.HandleFunc("/api/block", s.handleBlock)
	return mux
}

// ListenAndServe menjalankan HTTP server hingga dihentikan.
func (s *Server) ListenAndServe() error {
	return s.httpServer.ListenAndServe()
}

// Shutdown menghentikan HTTP server secara graceful.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method tidak diizinkan")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleBlacklist(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		domains := s.store.ListBlocked()
		if domains == nil {
			domains = []string{}
		}
		writeJSON(w, http.StatusOK, domains)

	case http.MethodDelete:
		rawDomain := r.URL.Query().Get("domain")
		norm := store.NormalizeDomain(rawDomain)
		if !isValidDomainInput(norm) {
			writeJSONError(w, http.StatusBadRequest, "parameter domain tidak valid")
			return
		}
		if err := s.store.RemoveDomain(norm); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"status": "removed",
			"domain": norm,
		})

	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method tidak diizinkan")
	}
}

func (s *Server) handleBlock(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method tidak diizinkan")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	var req blockRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}

	norm := store.NormalizeDomain(req.Domain)
	if !isValidDomainInput(norm) || isReservedLocalDomain(norm) {
		writeJSONError(w, http.StatusBadRequest, "domain tidak valid atau tidak boleh diblokir")
		return
	}

	if err := s.store.AddDomain(norm); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	log.Printf("[API] blokir domain=%s reason=%q", norm, strings.TrimSpace(req.Reason))
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "blocked",
		"domain": norm,
	})
}

func isValidDomainInput(norm string) bool {
	if norm == "" || len(norm) > 253 {
		return false
	}
	if strings.ContainsAny(norm, " \t\r\n/\\:@") {
		return false
	}
	return true
}

// isReservedLocalDomain mencegah domain loopback/lokal masuk ke blacklist.
func isReservedLocalDomain(norm string) bool {
	return norm == "localhost" ||
		strings.HasSuffix(norm, ".localhost") ||
		norm == "127.0.0.1" ||
		norm == "::1" ||
		norm == "0.0.0.0"
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
