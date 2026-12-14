package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/analytics"
	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
)

type stubCountProvider int

func (s stubCountProvider) Count() int { return int(s) }

func newTestAPIServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	st, err := store.New(filepath.Join(t.TempDir(), "blacklist.json"))
	if err != nil {
		t.Fatalf("gagal membuat store: %v", err)
	}
	srv, err := NewServer(DefaultAddr, st)
	if err != nil {
		t.Fatalf("gagal membuat api server: %v", err)
	}
	srv.SetBlocklist(stubCountProvider(500))
	return srv, st
}

func TestNewServerRejectsNonLoopback(t *testing.T) {
	st, err := store.New(filepath.Join(t.TempDir(), "blacklist.json"))
	if err != nil {
		t.Fatalf("gagal membuat store: %v", err)
	}
	if _, err := NewServer("0.0.0.0:8787", st); err == nil {
		t.Fatal("NewServer harus menolak bind ke 0.0.0.0")
	}
}

func TestHealthEndpoint(t *testing.T) {
	srv, _ := newTestAPIServer(t)
	h := srv.Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, ingin 200", rec.Code)
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("gagal decode response: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("status body = %q, ingin ok", body["status"])
	}
}

func TestBlockListAndDeleteFlow(t *testing.T) {
	srv, st := newTestAPIServer(t)
	h := srv.Handler()

	// 1. Awalnya blacklist kosong.
	reqList := httptest.NewRequest(http.MethodGet, "/api/blacklist", nil)
	recList := httptest.NewRecorder()
	h.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK {
		t.Fatalf("GET /api/blacklist status = %d, ingin 200", recList.Code)
	}
	var initial []string
	if err := json.Unmarshal(recList.Body.Bytes(), &initial); err != nil {
		t.Fatalf("gagal decode blacklist awal: %v", err)
	}
	if len(initial) != 0 {
		t.Fatalf("blacklist awal = %v, ingin kosong", initial)
	}

	// 2. POST /api/block menambahkan domain ke store.
	payload := []byte(`{"domain":"WWW.ContohSlot.SITE.","reason":"domain:slot, togel"}`)
	reqBlock := httptest.NewRequest(http.MethodPost, "/api/block", bytes.NewReader(payload))
	recBlock := httptest.NewRecorder()
	h.ServeHTTP(recBlock, reqBlock)
	if recBlock.Code != http.StatusOK {
		t.Fatalf("POST /api/block status = %d, ingin 200, body=%s", recBlock.Code, recBlock.Body.String())
	}
	if !st.IsBlocked("contohslot.site") {
		t.Fatal("domain seharusnya terblokir di store")
	}

	// 3. GET /api/blacklist mengembalikan domain yang sudah dinormalisasi.
	recList2 := httptest.NewRecorder()
	h.ServeHTTP(recList2, httptest.NewRequest(http.MethodGet, "/api/blacklist", nil))
	var got []string
	if err := json.Unmarshal(recList2.Body.Bytes(), &got); err != nil {
		t.Fatalf("gagal decode blacklist: %v", err)
	}
	want := []string{"contohslot.site"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("blacklist = %v, ingin %v", got, want)
	}

	// 4. DELETE /api/blacklist?domain=... menghapus domain dari store.
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/blacklist?domain=contohslot.site", nil)
	recDel := httptest.NewRecorder()
	h.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusOK {
		t.Fatalf("DELETE /api/blacklist status = %d, ingin 200", recDel.Code)
	}
	if st.IsBlocked("contohslot.site") {
		t.Fatal("domain seharusnya sudah terhapus dari store")
	}
}

func TestWhitelistStatsLogsAndSSEEndpoints(t *testing.T) {
	srv, st := newTestAPIServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Buka koneksi SSE /api/events.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	reqSSE, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("gagal membuat request SSE: %v", err)
	}
	respSSE, err := http.DefaultClient.Do(reqSSE)
	if err != nil {
		t.Fatalf("gagal membuka stream SSE: %v", err)
	}
	defer respSSE.Body.Close()

	// 2. Picu blokir via POST /api/block dan baca event dari stream SSE.
	respBlock, err := http.Post(ts.URL+"/api/block", "application/json", strings.NewReader(`{"domain":"zeus88.site","reason":"test sse"}`))
	if err != nil {
		t.Fatalf("POST /api/block gagal: %v", err)
	}
	_ = respBlock.Body.Close()

	scanner := bufio.NewScanner(respSSE.Body)
	var sseEvent store.BlockEvent
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			rawJSON := strings.TrimPrefix(line, "data: ")
			if err := json.Unmarshal([]byte(rawJSON), &sseEvent); err != nil {
				t.Fatalf("gagal decode payload SSE: %v", err)
			}
			break
		}
	}
	if sseEvent.Domain != "zeus88.site" {
		t.Fatalf("SSE event domain = %q, ingin zeus88.site", sseEvent.Domain)
	}

	// 3. Cek GET /api/stats dan GET /api/logs.
	respStats, err := http.Get(ts.URL + "/api/stats")
	if err != nil {
		t.Fatalf("GET /api/stats gagal: %v", err)
	}
	defer respStats.Body.Close()
	var stats Stats
	if err := json.NewDecoder(respStats.Body).Decode(&stats); err != nil {
		t.Fatalf("decode stats gagal: %v", err)
	}
	if stats.LocalBlacklistCount != 1 || stats.CommunityBlockCount != 500 || stats.TotalBlockedDomains != 501 || stats.SessionBlockedCount != 1 {
		t.Fatalf("stats tidak sesuai: %+v", stats)
	}

	respLogs, err := http.Get(ts.URL + "/api/logs")
	if err != nil {
		t.Fatalf("GET /api/logs gagal: %v", err)
	}
	defer respLogs.Body.Close()
	var logs []store.BlockEvent
	if err := json.NewDecoder(respLogs.Body).Decode(&logs); err != nil {
		t.Fatalf("decode logs gagal: %v", err)
	}
	if len(logs) != 1 || logs[0].Domain != "zeus88.site" {
		t.Fatalf("logs tidak sesuai: %+v", logs)
	}

	// 4. Uji POST, GET, dan DELETE /api/whitelist.
	respWL, err := http.Post(ts.URL+"/api/whitelist", "application/json", strings.NewReader(`{"domain":"portal-kampus.ac.id"}`))
	if err != nil || respWL.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/whitelist gagal: err=%v", err)
	}
	_ = respWL.Body.Close()
	if !st.IsWhitelisted("portal-kampus.ac.id") {
		t.Fatal("portal-kampus.ac.id seharusnya masuk whitelist")
	}

	reqDelWL, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/whitelist?domain=portal-kampus.ac.id", nil)
	respDelWL, err := http.DefaultClient.Do(reqDelWL)
	if err != nil || respDelWL.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/whitelist gagal: err=%v", err)
	}
	_ = respDelWL.Body.Close()
	if st.IsWhitelisted("portal-kampus.ac.id") {
		t.Fatal("portal-kampus.ac.id seharusnya sudah dihapus dari whitelist")
	}
}

func TestBlockValidation(t *testing.T) {
	srv, st := newTestAPIServer(t)
	h := srv.Handler()

	invalidPayloads := []string{
		`{"domain":"","reason":"empty"}`,
		`{"domain":"   ","reason":"whitespace"}`,
		`{"domain":"localhost","reason":"local"}`,
		`{"domain":"sub.localhost.","reason":"sub local"}`,
		`{"domain":"127.0.0.1","reason":"loopback"}`,
		`{"domain":"bad domain.com","reason":"space"}`,
		`{invalid json`,
	}

	for _, p := range invalidPayloads {
		req := httptest.NewRequest(http.MethodPost, "/api/block", bytes.NewBufferString(p))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("payload %s -> status %d, ingin 400", p, rec.Code)
		}
	}

	if got := st.ListBlocked(); len(got) != 0 {
		t.Fatalf("store seharusnya tetap kosong, malah berisi %v", got)
	}

	// DELETE tanpa parameter domain harus mengembalikan 400.
	recDel := httptest.NewRecorder()
	h.ServeHTTP(recDel, httptest.NewRequest(http.MethodDelete, "/api/blacklist", nil))
	if recDel.Code != http.StatusBadRequest {
		t.Fatalf("DELETE tanpa domain -> status %d, ingin 400", recDel.Code)
	}
}

func TestAnalyticsEndpointAndStoreHook(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(filepath.Join(dir, "blacklist.json"))
	if err != nil {
		t.Fatalf("gagal membuat store: %v", err)
	}
	an, err := analytics.New(filepath.Join(dir, "analytics.json"))
	if err != nil {
		t.Fatalf("gagal membuat analytics: %v", err)
	}
	defer func() { _ = an.Close() }()

	st.SetOnBlock(func(ev store.BlockEvent) {
		if ev.Source != "compromised-official" {
			an.RecordNow()
		}
	})

	srv, err := NewServer(DefaultAddr, st)
	if err != nil {
		t.Fatalf("gagal membuat api server: %v", err)
	}
	srv.SetAnalytics(an)
	h := srv.Handler()

	// Simulasikan blokir dari berbagai sumber; compromised-official tidak dihitung sebagai blokir.
	st.RecordBlock("judol-a.site", "dns", "local blacklist")
	st.RecordBlock("jp-api.namesvr.com", "judol-infra", "judol backend infra")
	st.RecordBlock("cerveceriaruas.com", "dns-correlation", "DNS correlation")
	st.RecordBlock("contoh.go.id", "compromised-official", "warning only")

	today := time.Now().In(time.Local).Format("2006-01-02")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/analytics?range=day&date="+today, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/analytics status = %d, ingin 200, body=%s", rec.Code, rec.Body.String())
	}

	var rep analytics.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatalf("gagal decode report analytics: %v", err)
	}
	if rep.Range != "day" || len(rep.Buckets) != 24 || rep.Total != 3 {
		t.Fatalf("report analytics tidak sesuai: range=%s len=%d total=%d", rep.Range, len(rep.Buckets), rep.Total)
	}

	// Range tidak valid harus mengembalikan 400 Bad Request.
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, httptest.NewRequest(http.MethodGet, "/api/analytics?range=hourly", nil))
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/analytics?range=hourly -> status %d, ingin 400", recBad.Code)
	}
}
