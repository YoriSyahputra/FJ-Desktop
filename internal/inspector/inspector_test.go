package inspector

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
			// Halaman AMP judol: domain netral, sinyal ada pada meta description dan amp-img alt.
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
			// Halaman SPA judol: domain netral dan body kosong (<div id="app">), sinyal murni dari script/link asset bundle.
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
			// Situs berita normal (meski memberitakan penindakan 1 kata kunci, skor tetap < 3).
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

	// 1. Enqueue halaman AMP judol & halaman SPA judol -> keduanya harus diblokir otomatis + kirim SSE event.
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

	if !st.IsBlocked("amp-promo.site") {
		t.Fatal("amp-promo.site seharusnya otomatis masuk blacklist store")
	}
	if !st.IsBlocked("portal-spa.xyz") {
		t.Fatal("portal-spa.xyz (SPA) seharusnya otomatis masuk blacklist store")
	}
	if blockedEvents["amp-promo.site"].Source != "inspector" || blockedEvents["portal-spa.xyz"].Source != "inspector" {
		t.Fatalf("source event seharusnya 'inspector': %+v", blockedEvents)
	}

	// 2. Enqueue situs berita normal -> TIDAK diblokir dan masuk safeCache 24 jam.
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

	// Pastikan domain di safeCache 24 jam tidak memicu HTTP request ulang.
	if insp.Enqueue("berita-nasional.id") {
		t.Fatal("Enqueue kedua untuk domain yang sudah di safeCache seharusnya ditolak")
	}
	if got := newsHits.Load(); got != 1 {
		t.Fatalf("jumlah HTTP request ke berita-nasional.id = %d, ingin 1", got)
	}
}
