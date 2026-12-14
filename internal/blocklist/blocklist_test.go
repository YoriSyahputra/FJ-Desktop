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

	initialCache := "# HaGeZi sample\ncachedjudol.site\n0.0.0.0 hostsjudol.xyz\n"
	if err := os.WriteFile(cachePath, []byte(initialCache), 0o644); err != nil {
		t.Fatalf("gagal menulis cache awal: %v", err)
	}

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
}

func TestBlocklistMultiURLFallbackAndHostsParsing(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "community_blacklist.txt")

	// URL pertama mensimulasikan 404 (seperti endpoint lama yang berubah).
	notFoundSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer notFoundSrv.Close()

	// URL fallback kedua menyajikan campuran format wildcard, plain domain, dan StevenBlack hosts.
	fallbackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`# Mixed format gambling blocklist
127.0.0.1 localhost
127.0.0.1 localhost.localdomain
255.255.255.255 broadcasthost
::1 ip6-localhost
0.0.0.0 0.0.0.0
0.0.0.0 007win.com
*.wildcardslot.org
plainjudol.homes
||adblockslot.net^
`))
	}))
	defer fallbackSrv.Close()

	bl := New(cachePath, notFoundSrv.URL, fallbackSrv.URL)
	if err := bl.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh dengan fallback seharusnya sukses: %v", err)
	}

	if bl.Count() != 4 {
		t.Fatalf("Count = %d, ingin 4 (entry localhost/broadcasthost harus diabaikan)", bl.Count())
	}
	for _, blocked := range []string{"007win.com", "rtp.wildcardslot.org", "plainjudol.homes", "adblockslot.net"} {
		if !bl.IsBlocked(blocked) {
			t.Errorf("domain %s seharusnya terblokir", blocked)
		}
	}
	for _, safe := range []string{"localhost", "localhost.localdomain", "broadcasthost"} {
		if bl.IsBlocked(safe) {
			t.Errorf("entry sistem %s tidak boleh ikut terblokir", safe)
		}
	}
}
