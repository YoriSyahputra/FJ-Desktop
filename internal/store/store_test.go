package store

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func newTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "blacklist.json")
	s, err := New(path)
	if err != nil {
		t.Fatalf("gagal membuat store: %v", err)
	}
	return s, path
}

func TestAddAndRemoveDomain(t *testing.T) {
	s, path := newTestStore(t)

	if err := s.AddDomain("WWW.ContohJudol.SITE."); err != nil {
		t.Fatalf("AddDomain gagal: %v", err)
	}

	if !s.IsBlocked("contohjudol.site") {
		t.Fatal("domain seharusnya terblokir setelah AddDomain")
	}
	if !s.IsBlocked("www.contohjudol.site.") {
		t.Fatal("domain dengan prefix www. dan trailing dot seharusnya tetap terblokir")
	}

	// Pastikan data tersimpan ke disk dan terbaca ulang oleh instance baru.
	reloaded, err := New(path)
	if err != nil {
		t.Fatalf("gagal memuat ulang store dari disk: %v", err)
	}
	if !reloaded.IsBlocked("contohjudol.site") {
		t.Fatal("domain seharusnya masih terblokir setelah reload dari JSON")
	}

	if err := s.RemoveDomain("contohjudol.site"); err != nil {
		t.Fatalf("RemoveDomain gagal: %v", err)
	}
	if s.IsBlocked("contohjudol.site") {
		t.Fatal("domain seharusnya tidak lagi terblokir setelah RemoveDomain")
	}

	reloadedAfterRemove, err := New(path)
	if err != nil {
		t.Fatalf("gagal memuat ulang store setelah hapus: %v", err)
	}
	if reloadedAfterRemove.IsBlocked("contohjudol.site") {
		t.Fatal("domain seharusnya terhapus dari file JSON setelah RemoveDomain")
	}
}

func TestSubdomainMatching(t *testing.T) {
	s, _ := newTestStore(t)

	if err := s.AddDomain("koislot.homes"); err != nil {
		t.Fatalf("AddDomain gagal: %v", err)
	}

	cases := []struct {
		domain  string
		blocked bool
	}{
		{"koislot.homes", true},
		{"rtp.koislot.homes", true},
		{"cdn.rtp.koislot.homes.", true},
		{"www.rtp.koislot.homes", true},
		{"notkoislot.homes", false},
		{"koislot.homes.example.com", false},
	}

	for _, tc := range cases {
		if got := s.IsBlocked(tc.domain); got != tc.blocked {
			t.Errorf("IsBlocked(%q) = %v, ingin %v", tc.domain, got, tc.blocked)
		}
	}
}

func TestWhitelistOverrideAndPersistence(t *testing.T) {
	s, path := newTestStore(t)

	// Default whitelist harus menang meskipun ditambahkan ke blacklist.
	if err := s.AddDomain("google.com"); err != nil {
		t.Fatalf("AddDomain gagal: %v", err)
	}
	if s.IsBlocked("google.com") {
		t.Fatal("google.com di default whitelist tidak boleh diblokir")
	}
	if s.IsBlocked("mail.google.com.") {
		t.Fatal("subdomain dari default whitelist tidak boleh diblokir")
	}
	if err := s.RemoveWhitelist("google.com"); err == nil {
		t.Fatal("menghapus domain default whitelist seharusnya mengembalikan error")
	}

	// Custom whitelist harus menang atas blacklist dan tersimpan ke whitelist.json.
	if err := s.AddDomain("kampus.ac.id"); err != nil {
		t.Fatalf("AddDomain gagal: %v", err)
	}
	if err := s.AddWhitelist("kampus.ac.id"); err != nil {
		t.Fatalf("AddWhitelist gagal: %v", err)
	}
	if s.IsBlocked("kampus.ac.id") || s.IsBlocked("portal.kampus.ac.id") {
		t.Fatal("domain yang di-whitelist harus selalu menang atas blacklist")
	}

	reloaded, err := New(path)
	if err != nil {
		t.Fatalf("gagal reload store: %v", err)
	}
	if !reloaded.IsWhitelisted("portal.kampus.ac.id") {
		t.Fatal("custom whitelist seharusnya persisten setelah reload")
	}

	if err := reloaded.RemoveWhitelist("kampus.ac.id"); err != nil {
		t.Fatalf("RemoveWhitelist gagal: %v", err)
	}
	if reloaded.IsWhitelisted("kampus.ac.id") {
		t.Fatal("kampus.ac.id seharusnya sudah terhapus dari custom whitelist")
	}
}

func TestRingBufferLogsAndSSEEvents(t *testing.T) {
	s, _ := newTestStore(t)

	ch, unsub := s.SubscribeEvents()
	defer unsub()

	s.RecordBlock("koislot.homes", "inspector", "skor=5")
	select {
	case ev := <-ch:
		if ev.Domain != "koislot.homes" || ev.Source != "inspector" {
			t.Fatalf("event tidak sesuai: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout menunggu event SSE dari SubscribeEvents")
	}

	// Uji ring buffer maksimal 100 entri.
	for i := 0; i < 120; i++ {
		s.RecordBlock(fmt.Sprintf("judol-%d.site", i), "dns", "test")
	}

	logs := s.ListLogs()
	if len(logs) != maxLogEntries {
		t.Fatalf("panjang ring buffer = %d, ingin %d", len(logs), maxLogEntries)
	}
	if logs[len(logs)-1].Domain != "judol-119.site" {
		t.Fatalf("entri terakhir = %q, ingin judol-119.site", logs[len(logs)-1].Domain)
	}
	if s.SessionBlocks() != 121 {
		t.Fatalf("SessionBlocks = %d, ingin 121", s.SessionBlocks())
	}
}

func TestConcurrentAccess(t *testing.T) {
	s, _ := newTestStore(t)

	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			domain := fmt.Sprintf("slot%d.example", id)
			_, _ = s.BlockDomain(domain, "inspector", "concurrent")
			_ = s.IsBlocked("sub." + domain)
			_ = s.ListBlocked()
			_ = s.ListLogs()
			if id%2 == 0 {
				if err := s.RemoveDomain(domain); err != nil {
					t.Errorf("RemoveDomain(%s) gagal: %v", domain, err)
				}
			}
		}(i)
	}
	wg.Wait()
}
