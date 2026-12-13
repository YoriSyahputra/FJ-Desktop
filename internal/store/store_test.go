package store

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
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

func TestWhitelistOverride(t *testing.T) {
	s, _ := newTestStore(t)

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

	// Custom whitelist juga harus menang atas blacklist.
	if err := s.AddDomain("kampus.ac.id"); err != nil {
		t.Fatalf("AddDomain gagal: %v", err)
	}
	s.AddWhitelist("kampus.ac.id")
	if s.IsBlocked("kampus.ac.id") || s.IsBlocked("portal.kampus.ac.id") {
		t.Fatal("domain yang di-whitelist harus selalu menang atas blacklist")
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
			if err := s.AddDomain(domain); err != nil {
				t.Errorf("AddDomain(%s) gagal: %v", domain, err)
			}
			_ = s.IsBlocked("sub." + domain)
			_ = s.ListBlocked()
			if id%2 == 0 {
				if err := s.RemoveDomain(domain); err != nil {
					t.Errorf("RemoveDomain(%s) gagal: %v", domain, err)
				}
			}
		}(i)
	}
	wg.Wait()
}
