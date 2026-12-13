package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// defaultWhitelist berisi domain aman yang tidak boleh diblokir oleh sinkhole.
var defaultWhitelist = []string{
	"localhost",
	"google.com",
	"googleapis.com",
	"gstatic.com",
	"youtube.com",
	"youtu.be",
	"github.com",
	"githubusercontent.com",
	"cloudflare.com",
	"1.1.1.1",
	"8.8.8.8",
}

// Store mengelola daftar domain blacklist dan whitelist secara thread-safe
// serta menyinkronkan perubahan blacklist ke file JSON secara atomic.
type Store struct {
	mu        sync.RWMutex
	blacklist map[string]bool
	whitelist map[string]bool
	filePath  string
}

// New membuat instance Store baru, mengisi default whitelist, dan memuat
// daftar blacklist dari filePath jika file sudah ada.
func New(filePath string) (*Store, error) {
	if strings.TrimSpace(filePath) == "" {
		return nil, errors.New("filePath tidak boleh kosong")
	}

	s := &Store{
		blacklist: make(map[string]bool),
		whitelist: make(map[string]bool),
		filePath:  filePath,
	}

	for _, d := range defaultWhitelist {
		if norm := NormalizeDomain(d); norm != "" {
			s.whitelist[norm] = true
		}
	}

	if err := s.load(); err != nil {
		return nil, err
	}

	return s, nil
}

// NormalizeDomain menormalkan nama domain: trim spasi, lowercase,
// hapus trailing dot dari query DNS, dan hapus prefix "www.".
func NormalizeDomain(domain string) string {
	d := strings.TrimSpace(domain)
	d = strings.ToLower(d)
	d = strings.TrimRight(d, ".")
	d = strings.TrimPrefix(d, "www.")
	return d
}

// IsBlocked memeriksa apakah domain atau induk subdomainnya masuk blacklist.
// Whitelist selalu memiliki prioritas lebih tinggi daripada blacklist.
func (s *Store) IsBlocked(domain string) bool {
	norm := NormalizeDomain(domain)
	if norm == "" {
		return false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if matchesDomainMap(s.whitelist, norm) {
		return false
	}
	return matchesDomainMap(s.blacklist, norm)
}

// AddDomain menambahkan domain ke blacklist dan menyimpannya ke disk secara atomic.
func (s *Store) AddDomain(domain string) error {
	norm := NormalizeDomain(domain)
	if norm == "" {
		return errors.New("domain tidak valid")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.blacklist[norm] {
		return nil
	}

	s.blacklist[norm] = true
	return s.saveLocked()
}

// RemoveDomain menghapus domain dari blacklist dan memperbarui file JSON.
func (s *Store) RemoveDomain(domain string) error {
	norm := NormalizeDomain(domain)
	if norm == "" {
		return errors.New("domain tidak valid")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.blacklist[norm] {
		return nil
	}

	delete(s.blacklist, norm)
	return s.saveLocked()
}

// AddWhitelist menambahkan domain ke whitelist di memori.
func (s *Store) AddWhitelist(domain string) {
	norm := NormalizeDomain(domain)
	if norm == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.whitelist[norm] = true
}

// ListBlocked mengembalikan salinan daftar domain yang diblokir dalam urutan alfabetis.
func (s *Store) ListBlocked() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.sortedBlacklistLocked()
}

// matchesDomainMap mengecek kecocokan persis maupun kecocokan parent domain
// (contoh: "rtp.koislot.homes" cocok jika "koislot.homes" ada di map).
func matchesDomainMap(m map[string]bool, normDomain string) bool {
	cur := normDomain
	for {
		if m[cur] {
			return true
		}
		idx := strings.IndexByte(cur, '.')
		if idx == -1 || idx+1 >= len(cur) {
			return false
		}
		cur = cur[idx+1:]
	}
}

func (s *Store) sortedBlacklistLocked() []string {
	domains := make([]string, 0, len(s.blacklist))
	for d := range s.blacklist {
		domains = append(domains, d)
	}
	sort.Strings(domains)
	return domains
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}

	var domains []string
	if err := json.Unmarshal(data, &domains); err != nil {
		return err
	}

	for _, d := range domains {
		if norm := NormalizeDomain(d); norm != "" {
			s.blacklist[norm] = true
		}
	}
	return nil
}

// saveLocked menulis blacklist ke file sementara di direktori yang sama,
// lalu melakukan rename agar pembaruan file berlangsung secara atomic.
func (s *Store) saveLocked() error {
	dir := filepath.Dir(s.filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	payload, err := json.MarshalIndent(s.sortedBlacklistLocked(), "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')

	tmpFile, err := os.CreateTemp(dir, "blacklist-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(payload); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.filePath); err != nil {
		return err
	}

	cleanup = false
	return nil
}
