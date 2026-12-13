package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNormalizeBaseURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "http://127.0.0.1:8787"},
		{"127.0.0.1:8787", "http://127.0.0.1:8787"},
		{"http://127.0.0.1:8787/", "http://127.0.0.1:8787"},
		{"https://localhost:9000/", "https://localhost:9000"},
	}

	for _, tc := range cases {
		if got := normalizeBaseURL(tc.in); got != tc.want {
			t.Errorf("normalizeBaseURL(%q) = %q, ingin %q", tc.in, got, tc.want)
		}
	}
}

func TestClientRESTAndSSEAutoReconnect(t *testing.T) {
	var sseAttempts atomic.Int32
	var mu sync.Mutex
	blacklist := []string{"koislot.homes"}
	whitelist := []string{"google.com"}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/stats":
			_ = json.NewEncoder(w).Encode(Stats{
				Status:              "ok",
				LocalBlacklistCount: len(blacklist),
				CommunityBlockCount: 1200,
				TotalBlockedDomains: len(blacklist) + 1200,
				WhitelistCount:      len(whitelist),
				SessionBlockedCount: 3,
			})

		case r.Method == http.MethodGet && r.URL.Path == "/api/logs":
			_ = json.NewEncoder(w).Encode([]BlockEvent{
				{Time: "2026-12-14T03:00:00Z", Domain: "koislot.homes", Source: "dns", Reason: "local blacklist"},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/api/blacklist":
			mu.Lock()
			_ = json.NewEncoder(w).Encode(blacklist)
			mu.Unlock()

		case r.Method == http.MethodPost && r.URL.Path == "/api/block":
			var req struct {
				Domain string `json:"domain"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			blacklist = append(blacklist, req.Domain)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodDelete && r.URL.Path == "/api/blacklist":
			target := r.URL.Query().Get("domain")
			mu.Lock()
			var next []string
			for _, d := range blacklist {
				if d != target {
					next = append(next, d)
				}
			}
			blacklist = next
			mu.Unlock()
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodGet && r.URL.Path == "/api/whitelist":
			mu.Lock()
			_ = json.NewEncoder(w).Encode(whitelist)
			mu.Unlock()

		case r.Method == http.MethodPost && r.URL.Path == "/api/whitelist":
			var req struct {
				Domain string `json:"domain"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			whitelist = append(whitelist, req.Domain)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodDelete && r.URL.Path == "/api/whitelist":
			target := r.URL.Query().Get("domain")
			mu.Lock()
			var next []string
			for _, d := range whitelist {
				if d != target {
					next = append(next, d)
				}
			}
			whitelist = next
			mu.Unlock()
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodGet && r.URL.Path == "/api/events":
			attempt := sseAttempts.Add(1)
			if attempt == 1 {
				// Simulasi daemon belum siap / putus di koneksi pertama untuk uji auto-reconnect.
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			flusher := w.(http.Flusher)
			_, _ = fmt.Fprint(w, ": connected\n\n")
			_, _ = fmt.Fprint(w, `data: {"time":"2026-12-14T03:10:00Z","domain":"zeus88.site","source":"inspector","reason":"skor=4"}`+"\n\n")
			flusher.Flush()
			<-r.Context().Done()

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	client := NewClient(ts.URL)
	client.reconnectDelay = 20 * time.Millisecond
	ctx := context.Background()

	stats, err := client.GetStats(ctx)
	if err != nil || stats.CommunityBlockCount != 1200 {
		t.Fatalf("GetStats gagal: stats=%+v err=%v", stats, err)
	}

	if err := client.BlockDomain(ctx, "slot88.xyz", "manual"); err != nil {
		t.Fatalf("BlockDomain gagal: %v", err)
	}
	bl, err := client.GetBlacklist(ctx)
	if err != nil || !reflect.DeepEqual(bl, []string{"koislot.homes", "slot88.xyz"}) {
		t.Fatalf("GetBlacklist = %v, err=%v", bl, err)
	}
	if err := client.RemoveBlacklist(ctx, "slot88.xyz"); err != nil {
		t.Fatalf("RemoveBlacklist gagal: %v", err)
	}

	if err := client.AddWhitelist(ctx, "kampus.ac.id"); err != nil {
		t.Fatalf("AddWhitelist gagal: %v", err)
	}
	if err := client.RemoveWhitelist(ctx, "kampus.ac.id"); err != nil {
		t.Fatalf("RemoveWhitelist gagal: %v", err)
	}

	// Uji SSE auto-reconnect: koneksi pertama 503, koneksi kedua mengirim event.
	sseCtx, sseCancel := context.WithCancel(context.Background())
	defer sseCancel()

	var statusMu sync.Mutex
	var statuses []bool
	eventCh := make(chan BlockEvent, 2)

	done := make(chan struct{})
	go func() {
		defer close(done)
		client.StreamEvents(sseCtx, func(online bool) {
			statusMu.Lock()
			statuses = append(statuses, online)
			statusMu.Unlock()
		}, func(ev BlockEvent) {
			eventCh <- ev
		})
	}()

	select {
	case ev := <-eventCh:
		if ev.Domain != "zeus88.site" || ev.Source != "inspector" {
			t.Fatalf("event SSE tidak sesuai: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout menunggu event SSE setelah auto-reconnect")
	}

	sseCancel()
	<-done

	statusMu.Lock()
	defer statusMu.Unlock()
	if len(statuses) < 2 || statuses[0] != false || statuses[len(statuses)-1] != true {
		t.Fatalf("urutan status auto-reconnect tidak sesuai: %v", statuses)
	}
}
