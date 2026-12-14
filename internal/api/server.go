package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/analytics"
	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
)

const DefaultAddr = "127.0.0.1:8787"

// CountProvider menyediakan jumlah domain pada blocklist komunitas untuk endpoint statistik.
type CountProvider interface {
	Count() int
}

// Stats merepresentasikan ringkasan statistik daemon untuk dashboard GUI.
type Stats struct {
	Status              string `json:"status"`
	LocalBlacklistCount int    `json:"local_blacklist_count"`
	CommunityBlockCount int    `json:"community_blocklist_count"`
	TotalBlockedDomains int    `json:"total_blocked_domains"`
	WhitelistCount      int    `json:"whitelist_count"`
	SessionBlockedCount uint64 `json:"session_blocked_count"`
}

// AnalyticsProvider menyediakan query data analitik kalender (day|week|month|year).
type AnalyticsProvider interface {
	Query(rangeType, dateStr string) (analytics.Report, error)
}

// Server menyediakan Local HTTP API + SSE stream untuk GUI native dan sensor browser.
type Server struct {
	store      *store.Store
	blocklist  CountProvider
	analytics  AnalyticsProvider
	httpServer *http.Server
}

type blockRequest struct {
	Domain string `json:"domain"`
	Reason string `json:"reason"`
}

type whitelistRequest struct {
	Domain string `json:"domain"`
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

// SetBlocklist memasang referensi blocklist komunitas untuk pelaporan jumlah domain di /api/stats.
func (s *Server) SetBlocklist(cp CountProvider) {
	s.blocklist = cp
}

// SetAnalytics memasang provider analitik kalender untuk endpoint /api/analytics.
func (s *Server) SetAnalytics(ap AnalyticsProvider) {
	s.analytics = ap
}

// Handler mengembalikan http.Handler dengan seluruh route API yang terdaftar.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/stats", s.handleStats)
	mux.HandleFunc("/api/analytics", s.handleAnalytics)
	mux.HandleFunc("/api/logs", s.handleLogs)
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.HandleFunc("/api/blacklist", s.handleBlacklist)
	mux.HandleFunc("/api/block", s.handleBlock)
	mux.HandleFunc("/api/whitelist", s.handleWhitelist)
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

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method tidak diizinkan")
		return
	}

	localCount := s.store.BlockedCount()
	commCount := 0
	if s.blocklist != nil {
		commCount = s.blocklist.Count()
	}

	writeJSON(w, http.StatusOK, Stats{
		Status:              "ok",
		LocalBlacklistCount: localCount,
		CommunityBlockCount: commCount,
		TotalBlockedDomains: localCount + commCount,
		WhitelistCount:      s.store.WhitelistCount(),
		SessionBlockedCount: s.store.SessionBlocks(),
	})
}

func (s *Server) handleAnalytics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method tidak diizinkan")
		return
	}
	if s.analytics == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "modul analitik belum aktif")
		return
	}

	q := r.URL.Query()
	report, err := s.analytics.Query(q.Get("range"), q.Get("date"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method tidak diizinkan")
		return
	}

	logs := s.store.ListLogs()
	if logs == nil {
		logs = []store.BlockEvent{}
	}
	writeJSON(w, http.StatusOK, logs)
}

// handleEvents mengalirkan event pemblokiran secara real-time melalui Server-Sent Events (SSE).
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method tidak diizinkan")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming SSE tidak didukung")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	ch, unsubscribe := s.store.SubscribeEvents()
	defer unsubscribe()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			payload, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
				return
			}
			flusher.Flush()
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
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

	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "manual block"
	}

	if _, err := s.store.BlockDomain(norm, "dns", reason); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	log.Printf("[API] blokir domain=%s reason=%q", norm, reason)
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "blocked",
		"domain": norm,
	})
}

func (s *Server) handleWhitelist(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		domains := s.store.ListWhitelist()
		if domains == nil {
			domains = []string{}
		}
		writeJSON(w, http.StatusOK, domains)

	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
		var req whitelistRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "body JSON tidak valid")
			return
		}
		norm := store.NormalizeDomain(req.Domain)
		if !isValidDomainInput(norm) {
			writeJSONError(w, http.StatusBadRequest, "domain tidak valid")
			return
		}
		if err := s.store.AddWhitelist(norm); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"status": "whitelisted",
			"domain": norm,
		})

	case http.MethodDelete:
		norm := store.NormalizeDomain(r.URL.Query().Get("domain"))
		if !isValidDomainInput(norm) {
			writeJSONError(w, http.StatusBadRequest, "parameter domain tidak valid")
			return
		}
		if err := s.store.RemoveWhitelist(norm); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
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
