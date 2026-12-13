package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
)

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
