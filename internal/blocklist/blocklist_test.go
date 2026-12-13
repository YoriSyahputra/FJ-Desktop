package blocklist

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestBlocklistRefreshAndOfflineFallback(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "community_blacklist.txt")

	// Pre-populate cache lama untuk memverifikasi fallback saat offline.
	initialCache := "# HaGeZi sample\ncachedjudol.site\n0.0.0.0 hostsjudol.xyz\n"
	if err := os.WriteFile(cachePath, []byte(initialCache), 0o644); err != nil {
		t.Fatalf("gagal menulis cache awal: %v", err)
	}

	// Server gagal (500) -> cache lama harus tetap aktif tanpa error fatal.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failSrv.Close()

	bl := New(cachePath, failSrv.URL)
	if !bl.IsBlocked("cachedjudol.site") || !bl.IsBlocked("rtp.hostsjudol.xyz.") {
		t.Fatal("cache awal seharusnya langsung aktif untuk domain dan subdomain")
	}

	if err := bl.Refresh(context.Background()); err == nil {
		t.Fatal("Refresh ke server gagal seharusnya mengembalikan error non-fatal")
	}
	if !bl.IsBlocked("cachedjudol.site") {
		t.Fatal("cache lama tidak boleh hilang ketika Refresh gagal/offline")
	}

	// Server sukses -> daftar diperbarui dan tersimpan ke cachePath.
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("# Updated list\nnewgambling.homes\n||adblockslot.net^\n"))
	}))
	defer okSrv.Close()

	bl2 := New(cachePath, okSrv.URL)
	if err := bl2.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh gagal: %v", err)
	}
	if !bl2.IsBlocked("sub.newgambling.homes") || !bl2.IsBlocked("adblockslot.net") {
		t.Fatal("domain baru dari Refresh seharusnya langsung terblokir")
	}
	if bl2.Count() != 2 {
		t.Fatalf("Count = %d, ingin 2", bl2.Count())
	}
}
