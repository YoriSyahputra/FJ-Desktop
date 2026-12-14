package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const maxLogEntries = 100

// defaultWhitelist berisi domain sistem aman dan platform umum yang selalu dikecualikan dari pemblokiran.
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
	"pinterest.com",
	"facebook.com",
	"instagram.com",
	"x.com",
	"twitter.com",
	"reddit.com",
	"tiktok.com",
	"whatsapp.com",
	"telegram.org",
	"t.me",
	"discord.com",
	"linkedin.com",
	"microsoft.com",
	"apple.com",
	"mozilla.org",
	"amazonaws.com",
	"akamai.net",
	"fastly.net",
	"jsdelivr.net",
}

// BlockEvent merepresentasikan satu kejadian pemblokiran untuk riwayat log dan stream SSE.
type BlockEvent struct {
	Time   string `json:"time"`
	Domain string `json:"domain"`
	Source string `json:"source"`
	Reason string `json:"reason"`
}

// Store mengelola blacklist, whitelist, ring buffer log blokir, statistik sesi,
// serta broadcaster event real-time (SSE) secara thread-safe.
type Store struct {
	mu               sync.RWMutex
	blacklist        map[string]bool
	defaultWhitelist map[string]bool
	customWhitelist  map[string]bool
	filePath         string
	whitelistPath    string

	logs          []BlockEvent
	sessionBlocks uint64

	subsMu      sync.Mutex
	subscribers map[chan BlockEvent]struct{}

	onBlockMu sync.RWMutex
	onBlock   func(BlockEvent)
}

// New membuat instance Store baru, memuat default whitelist, serta membaca
// blacklist.json dan whitelist.json dari direktori data jika tersedia.
func New(filePath string) (*Store, error) {
	if strings.TrimSpace(filePath) == "" {
		return nil, errors.New("filePath tidak boleh kosong")
	}

	s := &Store{
		blacklist:        make(map[string]bool),
		defaultWhitelist: make(map[string]bool),
		customWhitelist:  make(map[string]bool),
		filePath:         filePath,
		whitelistPath:    filepath.Join(filepath.Dir(filePath), "whitelist.json"),
		logs:             make([]BlockEvent, 0, maxLogEntries),
		subscribers:      make(map[chan BlockEvent]struct{}),
	}

	for _, d := range defaultWhitelist {
		if norm := NormalizeDomain(d); norm != "" {
			s.defaultWhitelist[norm] = true
		}
	}

	if err := loadDomainFile(s.filePath, s.blacklist); err != nil {
		return nil, err
	}
	if err := loadDomainFile(s.whitelistPath, s.customWhitelist); err != nil {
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

// IsWhitelisted memeriksa apakah domain atau induknya terdaftar di default maupun custom whitelist.
func (s *Store) IsWhitelisted(domain string) bool {
	norm := NormalizeDomain(domain)
	if norm == "" {
		return false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.isWhitelistedLocked(norm)
}

// IsBlocked memeriksa apakah domain atau induk subdomainnya masuk blacklist lokal.
// Whitelist selalu memiliki prioritas lebih tinggi daripada blacklist.
func (s *Store) IsBlocked(domain string) bool {
	norm := NormalizeDomain(domain)
	if norm == "" {
		return false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.isWhitelistedLocked(norm) {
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
	return writeDomainFileAtomic(s.filePath, sortedKeys(s.blacklist))
}

// BlockDomain memblokir domain (jika belum masuk whitelist), menyimpannya ke disk,
// dan memancarkan BlockEvent jika domain baru ditambahkan atau dicatat.
func (s *Store) BlockDomain(domain, source, reason string) (bool, error) {
	norm := NormalizeDomain(domain)
	if norm == "" {
		return false, errors.New("domain tidak valid")
	}

	s.mu.Lock()
	if s.isWhitelistedLocked(norm) {
		s.mu.Unlock()
		return false, nil
	}

	added := false
	if !s.blacklist[norm] {
		s.blacklist[norm] = true
		if err := writeDomainFileAtomic(s.filePath, sortedKeys(s.blacklist)); err != nil {
			delete(s.blacklist, norm)
			s.mu.Unlock()
			return false, err
		}
		added = true
	}
	s.mu.Unlock()

	s.RecordBlock(norm, source, reason)
	return added, nil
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
	return writeDomainFileAtomic(s.filePath, sortedKeys(s.blacklist))
}

// AddWhitelist menambahkan domain ke custom whitelist dan menyimpannya ke whitelist.json secara atomic.
func (s *Store) AddWhitelist(domain string) error {
	norm := NormalizeDomain(domain)
	if norm == "" {
		return errors.New("domain tidak valid")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.defaultWhitelist[norm] || s.customWhitelist[norm] {
		return nil
	}

	s.customWhitelist[norm] = true
	return writeDomainFileAtomic(s.whitelistPath, sortedKeys(s.customWhitelist))
}

// RemoveWhitelist menghapus domain dari custom whitelist dan menyinkronkan whitelist.json.
func (s *Store) RemoveWhitelist(domain string) error {
	norm := NormalizeDomain(domain)
	if norm == "" {
		return errors.New("domain tidak valid")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.defaultWhitelist[norm] {
		return errors.New("domain whitelist bawaan sistem tidak dapat dihapus")
	}
	if !s.customWhitelist[norm] {
		return nil
	}

	delete(s.customWhitelist, norm)
	return writeDomainFileAtomic(s.whitelistPath, sortedKeys(s.customWhitelist))
}

// ListBlocked mengembalikan salinan daftar domain yang diblokir dalam urutan alfabetis.
func (s *Store) ListBlocked() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return sortedKeys(s.blacklist)
}

// BlockedCount mengembalikan jumlah domain di blacklist lokal.
func (s *Store) BlockedCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return len(s.blacklist)
}

// ListWhitelist mengembalikan gabungan default dan custom whitelist dalam urutan alfabetis.
func (s *Store) ListWhitelist() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	merged := make(map[string]bool, len(s.defaultWhitelist)+len(s.customWhitelist))
	for d := range s.defaultWhitelist {
		merged[d] = true
	}
	for d := range s.customWhitelist {
		merged[d] = true
	}
	return sortedKeys(merged)
}

// WhitelistCount mengembalikan jumlah total domain dalam daftar whitelist.
func (s *Store) WhitelistCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	count := len(s.defaultWhitelist)
	for d := range s.customWhitelist {
		if !s.defaultWhitelist[d] {
			count++
		}
	}
	return count
}

// RecordBlock menyimpan kejadian blokir ke ring buffer (maksimal 100 entri),
// menambah penghitung sesi, dan menyiarkan event ke seluruh subscriber SSE.
func (s *Store) RecordBlock(domain, source, reason string) BlockEvent {
	norm := NormalizeDomain(domain)
	ev := BlockEvent{
		Time:   time.Now().Format(time.RFC3339),
		Domain: norm,
		Source: strings.TrimSpace(source),
		Reason: strings.TrimSpace(reason),
	}

	s.mu.Lock()
	s.sessionBlocks++
	if len(s.logs) >= maxLogEntries {
		trimmed := make([]BlockEvent, maxLogEntries)
		copy(trimmed, s.logs[len(s.logs)-maxLogEntries+1:])
		trimmed[maxLogEntries-1] = ev
		s.logs = trimmed
	} else {
		s.logs = append(s.logs, ev)
	}
	s.mu.Unlock()

	s.subsMu.Lock()
	for ch := range s.subscribers {
		select {
		case ch <- ev:
		default:
			// Lewati subscriber SSE yang penuh agar tidak memblokir jalur DNS/Inspector.
		}
	}
	s.subsMu.Unlock()

	s.onBlockMu.RLock()
	hook := s.onBlock
	s.onBlockMu.RUnlock()
	if hook != nil {
		hook(ev)
	}

	return ev
}

// SetOnBlock mendaftarkan callback yang dipanggil setiap kali RecordBlock mencatat kejadian baru.
func (s *Store) SetOnBlock(fn func(BlockEvent)) {
	s.onBlockMu.Lock()
	s.onBlock = fn
	s.onBlockMu.Unlock()
}

// ListLogs mengembalikan salinan riwayat blokir terakhir (maksimal 100 entri).
func (s *Store) ListLogs() []BlockEvent {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]BlockEvent, len(s.logs))
	copy(out, s.logs)
	return out
}

// SessionBlocks mengembalikan jumlah total kejadian blokir selama sesi daemon berjalan.
func (s *Store) SessionBlocks() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.sessionBlocks
}

// SubscribeEvents mendaftarkan channel baru untuk menerima stream BlockEvent real-time.
func (s *Store) SubscribeEvents() (<-chan BlockEvent, func()) {
	ch := make(chan BlockEvent, 32)

	s.subsMu.Lock()
	s.subscribers[ch] = struct{}{}
	s.subsMu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			s.subsMu.Lock()
			delete(s.subscribers, ch)
			close(ch)
			s.subsMu.Unlock()
		})
	}
	return ch, unsubscribe
}

func (s *Store) isWhitelistedLocked(norm string) bool {
	return matchesDomainMap(s.defaultWhitelist, norm) || matchesDomainMap(s.customWhitelist, norm)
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

func sortedKeys(m map[string]bool) []string {
	domains := make([]string, 0, len(m))
	for d := range m {
		domains = append(domains, d)
	}
	sort.Strings(domains)
	return domains
}

func loadDomainFile(path string, target map[string]bool) error {
	data, err := os.ReadFile(path)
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
			target[norm] = true
		}
	}
	return nil
}

// writeDomainFileAtomic menulis slice domain ke file sementara di direktori yang sama,
// lalu melakukan rename agar pembaruan file berlangsung secara atomic.
func writeDomainFileAtomic(path string, domains []string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	payload, err := json.MarshalIndent(domains, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')

	tmpFile, err := os.CreateTemp(dir, "store-*.tmp")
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
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}

	cleanup = false
	return nil
}
