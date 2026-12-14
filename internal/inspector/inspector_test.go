package inspector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
)

func TestKeywordCountsComplete(t *testing.T) {
	if got := len(DomainKeywords); got != 20 {
		t.Fatalf("len(DomainKeywords) = %d, ingin 20", got)
	}
	if got := len(AssetKeywords); got != 10 {
		t.Fatalf("len(AssetKeywords) = %d, ingin 10", got)
	}
	if got := len(CoreKeywords); got != 23 {
		t.Fatalf("len(CoreKeywords) = %d, ingin 23", got)
	}
	if got := len(PageKeywords); got != 250 {
		t.Fatalf("len(PageKeywords) = %d, ingin 250", got)
	}
}

func TestInspectorAMPAndSPAJudolVsNormalNews(t *testing.T) {
	var newsHits atomic.Int32

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.Host {
		case "amp-promo.site":
			_, _ = w.Write([]byte(`<!doctype html>
<html ⚡>
<head>
  <title>Portal Hiburan Malam</title>
  <meta name="description" content="Daftar resmi bonus new member bebas potongan setiap hari">
</head>
<body>
  <amp-img src="/banner.webp" alt="Banner RTP Live Slot Gacor Hari Ini" width="600" height="300"></amp-img>
</body>
</html>`))

		case "portal-spa.xyz":
			_, _ = w.Write([]byte(`<!doctype html>
<html>
<head>
  <title>App Portal</title>
  <link rel="stylesheet" href="/assets/slot-game.8b12.css">
</head>
<body>
  <div id="app"></div>
  <script src="https://cdn.example.net/bundles/pragmatic.vendor.js"></script>
</body>
</html>`))

		case "berita-nasional.id":
			newsHits.Add(1)
			_, _ = w.Write([]byte(`<!doctype html>
<html>
<head>
  <title>Berita Nasional: Ekonomi Digital Tumbuh Positif</title>
  <meta name="description" content="Laporan perkembangan industri teknologi dan penindakan situs judi ilegal.">
</head>
<body>
  <article>
    <h1>Pemerintah Dorong Literasi Keamanan Siber</h1>
    <p>Masyarakat diimbau menjaga keamanan data pribadi saat bertransaksi daring.</p>
  </article>
  <script src="/static/js/main.bundle.js"></script>
</body>
</html>`))

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	st, err := store.New(filepath.Join(t.TempDir(), "blacklist.json"))
	if err != nil {
		t.Fatalf("gagal membuat store: %v", err)
	}

	eventsCh, unsub := st.SubscribeEvents()
	defer unsub()

	insp := New(
		st,
		WithURLBuilder(func(domain string) []string {
			return []string{ts.URL}
		}),
	)
	defer insp.Close()

	if !insp.Enqueue("amp-promo.site") {
		t.Fatal("Enqueue(amp-promo.site) seharusnya berhasil")
	}
	if !insp.Enqueue("portal-spa.xyz") {
		t.Fatal("Enqueue(portal-spa.xyz) seharusnya berhasil")
	}

	blockedEvents := make(map[string]store.BlockEvent)
	deadline := time.After(3 * time.Second)
	for len(blockedEvents) < 2 {
		select {
		case ev := <-eventsCh:
			blockedEvents[ev.Domain] = ev
		case <-deadline:
			t.Fatalf("timeout menunggu 2 event blokir inspector, baru terima: %+v", blockedEvents)
		}
	}

	if !st.IsBlocked("amp-promo.site") || !st.IsBlocked("portal-spa.xyz") {
		t.Fatal("amp-promo.site dan portal-spa.xyz seharusnya otomatis masuk blacklist store")
	}

	if !insp.Enqueue("berita-nasional.id") {
		t.Fatal("Enqueue(berita-nasional.id) seharusnya berhasil")
	}
	waitDeadline := time.Now().Add(3 * time.Second)
	for !insp.IsSafe("berita-nasional.id") {
		if time.Now().After(waitDeadline) {
			t.Fatal("timeout menunggu berita-nasional.id masuk safeCache")
		}
		time.Sleep(15 * time.Millisecond)
	}

	if st.IsBlocked("berita-nasional.id") {
		t.Fatal("situs berita normal tidak boleh diblokir")
	}
	if insp.Enqueue("berita-nasional.id") {
		t.Fatal("Enqueue kedua untuk domain yang sudah di safeCache seharusnya ditolak")
	}
	if got := newsHits.Load(); got != 1 {
		t.Fatalf("jumlah HTTP request ke berita-nasional.id = %d, ingin 1", got)
	}
}

func TestCloakingRedirectsOfficialGuardAndSingleflight(t *testing.T) {
	var singleflightHits atomic.Int32

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "parasite-cloak.org":
			// Server cloaking: hanya menampilkan judol jika Referer dari Google Search dan Accept-Language Indonesia.
			ref := r.Header.Get("Referer")
			lang := r.Header.Get("Accept-Language")
			if !strings.Contains(ref, "google.com") || !strings.Contains(lang, "id-ID") {
				_, _ = w.Write([]byte(`<html><head><title>Blog Kuliner</title></head><body><p>Resep soto ayam rumahan.</p></body></html>`))
				return
			}
			_, _ = w.Write([]byte(`<html><head><title>Slot Gacor Hari Ini</title></head><body><p>Daftar situs slot maxwin rtp live bonus new member.</p></body></html>`))

		case "redir-http.xyz":
			http.Redirect(w, r, "https://zeus88-vip.site/daftar", http.StatusFound)

		case "redir-meta.xyz":
			_, _ = w.Write([]byte(`<html><head><meta http-equiv="refresh" content="0; url=https://toto4d-resmi.org/login"></head><body>Loading...</body></html>`))

		case "redir-js.xyz":
			_, _ = w.Write([]byte(`<html><body><script>window.location.href = 'https://mahjong88-jp.net/promo';</script></body></html>`))

		case "disdik.contoh.go.id":
			// Situs resmi pemerintah yang terinjeksi halaman judol.
			_, _ = w.Write([]byte(`<html><head><title>Slot Gacor Maxwin</title></head><body><p>RTP Live tertinggi bonus new member bebas potongan.</p></body></html>`))

		case "dedup-check.site":
			singleflightHits.Add(1)
			time.Sleep(80 * time.Millisecond)
			_, _ = w.Write([]byte(`<html><head><title>Slot Gacor Maxwin</title></head><body><p>RTP Live bonus new member.</p></body></html>`))

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	st, err := store.New(filepath.Join(t.TempDir(), "blacklist.json"))
	if err != nil {
		t.Fatalf("gagal membuat store: %v", err)
	}

	eventsCh, unsub := st.SubscribeEvents()
	defer unsub()

	insp := New(
		st,
		WithURLBuilder(func(domain string) []string {
			return []string{ts.URL}
		}),
	)
	defer insp.Close()

	ctx := context.Background()

	// 1. Uji Anti-Cloaking (Referer Google + Accept-Language id-ID).
	blocked, done := insp.InspectPreFlight(ctx, "parasite-cloak.org", time.Second)
	if !done || !blocked || !st.IsBlocked("parasite-cloak.org") {
		t.Fatalf("cloaking site seharusnya terdeteksi dan diblokir: blocked=%v done=%v", blocked, done)
	}

	// 2. Uji HTTP 302, <meta http-equiv="refresh">, dan JS window.location redirect ke domain judol.
	if b, d := insp.InspectPreFlight(ctx, "redir-http.xyz", time.Second); !d || !b {
		t.Fatalf("redir-http.xyz seharusnya terblokir: blocked=%v done=%v", b, d)
	}
	if !st.IsBlocked("zeus88-vip.site") {
		t.Fatal("domain tujuan HTTP 302 redirect (zeus88-vip.site) harus ikut diblokir")
	}

	if b, d := insp.InspectPreFlight(ctx, "redir-meta.xyz", time.Second); !d || !b {
		t.Fatalf("redir-meta.xyz seharusnya terblokir: blocked=%v done=%v", b, d)
	}
	if !st.IsBlocked("toto4d-resmi.org") {
		t.Fatal("domain tujuan meta refresh (toto4d-resmi.org) harus ikut diblokir")
	}

	if b, d := insp.InspectPreFlight(ctx, "redir-js.xyz", time.Second); !d || !b {
		t.Fatalf("redir-js.xyz seharusnya terblokir: blocked=%v done=%v", b, d)
	}
	if !st.IsBlocked("mahjong88-jp.net") {
		t.Fatal("domain tujuan JS redirect (mahjong88-jp.net) harus ikut diblokir")
	}

	// 3. Uji Perlindungan Situs Resmi (.go.id): TIDAK masuk blacklist, tapi kirim SSE source="compromised-official".
	// Kuras dulu event sebelumnya dari channel.
drainLoop:
	for {
		select {
		case <-eventsCh:
		default:
			break drainLoop
		}
	}

	offBlocked, offDone := insp.InspectPreFlight(ctx, "disdik.contoh.go.id", time.Second)
	if !offDone || offBlocked {
		t.Fatalf("disdik.contoh.go.id tidak boleh diblokir otomatis: blocked=%v done=%v", offBlocked, offDone)
	}
	if st.IsBlocked("disdik.contoh.go.id") {
		t.Fatal("situs resmi .go.id TIDAK BOLEH masuk blacklist.json permanen")
	}

	select {
	case ev := <-eventsCh:
		if ev.Domain != "disdik.contoh.go.id" || ev.Source != "compromised-official" {
			t.Fatalf("event peringatan situs resmi tidak sesuai: %+v", ev)
		}
		if ev.Reason != compromisedReason {
			t.Fatalf("reason = %q, ingin %q", ev.Reason, compromisedReason)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout menunggu event SSE compromised-official")
	}

	// 4. Uji Singleflight Deduplication (5 query paralel ke domain yang sama -> hanya 1 HTTP GET).
	var wg sync.WaitGroup
	for k := 0; k < 5; k++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, d := insp.InspectPreFlight(ctx, "dedup-check.site", time.Second)
			if !d || !b {
				t.Errorf("dedup-check.site paralel gagal: blocked=%v done=%v", b, d)
			}
		}()
	}
	wg.Wait()
	if hits := singleflightHits.Load(); hits != 1 {
		t.Fatalf("singleflight gagal: jumlah HTTP request = %d, ingin tepat 1", hits)
	}

	// 5. Uji filter subdomain non-web (IsWebCandidate).
	for _, nonWeb := range []string{"cdn.portal.com", "static.portal.com", "api.service.io", "ns1.dns.net", "4.3.2.1.in-addr.arpa"} {
		if IsWebCandidate(nonWeb) {
			t.Errorf("IsWebCandidate(%q) = true, ingin false", nonWeb)
		}
	}
}
