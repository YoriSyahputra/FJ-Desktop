package blocklist

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
)

const (
	DefaultURL      = "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/wildcard/gambling-onlydomains.txt"
	RefreshInterval = 24 * time.Hour
	maxDownloadSize = 64 * 1024 * 1024
)

// DefaultURLs menyediakan rantai fallback sumber blocklist judi publik yang terverifikasi aktif (HTTP 200).
var DefaultURLs = []string{
	DefaultURL,
	"https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/gambling-onlydomains.txt",
	"https://raw.githubusercontent.com/StevenBlack/hosts/master/alternates/gambling-only/hosts",
	"https://blocklistproject.github.io/Lists/gambling.txt",
}

// Blocklist mengelola daftar domain judi publik dengan multi-URL fallback,
// cache file lokal, dan pembaruan berkala setiap 24 jam secara thread-safe.
type Blocklist struct {
	mu         sync.RWMutex
	domains    map[string]struct{}
	cachePath  string
	sourceURLs []string
	client     *http.Client
}

// New membuat instance Blocklist dengan dukungan multi-URL fallback dan langsung memuat cache lokal jika ada.
func New(cachePath string, sourceURLs ...string) *Blocklist {
	urls := resolveSourceURLs(sourceURLs)

	b := &Blocklist{
		domains:    make(map[string]struct{}),
		cachePath:  cachePath,
		sourceURLs: urls,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}

	if cachePath != "" {
		if n, err := b.loadFromCache(); err == nil && n > 0 {
			log.Printf("[BLOCKLIST] memuat %d domain dari cache lokal (%s)", n, cachePath)
		}
	}

	return b
}

func resolveSourceURLs(inputs []string) []string {
	var cleaned []string
	for _, raw := range inputs {
		for _, part := range strings.Split(raw, ",") {
			u := strings.TrimSpace(part)
			if u != "" {
				cleaned = append(cleaned, u)
			}
		}
	}

	if len(cleaned) == 0 {
		return append([]string(nil), DefaultURLs...)
	}
	// Jika hanya diberi DefaultURL bawaan CLI, sertakan pula seluruh URL fallback resmi.
	if len(cleaned) == 1 && cleaned[0] == DefaultURL {
		return append([]string(nil), DefaultURLs...)
	}
	return cleaned
}

// Start menjalankan pembaruan otomatis di background: unduh segera jika cache
// belum ada atau berusia >= 24 jam, lalu ulangi setiap 24 jam.
func (b *Blocklist) Start(ctx context.Context) {
	go func() {
		if b.needsInitialRefresh() {
			if err := b.Refresh(ctx); err != nil {
				log.Printf("[BLOCKLIST] gagal unduh pembaruan (tetap memakai cache lokal): %v", err)
			}
		}

		ticker := time.NewTicker(RefreshInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := b.Refresh(ctx); err != nil {
					log.Printf("[BLOCKLIST] gagal refresh berkala (tetap memakai cache lokal): %v", err)
				}
			}
		}
	}()
}

// Refresh mencoba mengunduh daftar domain dari sourceURLs secara berurutan (fallback jika gagal/404).
func (b *Blocklist) Refresh(ctx context.Context) error {
	var errs []error

	for idx, srcURL := range b.sourceURLs {
		raw, parsed, err := b.fetchAndParse(ctx, srcURL)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", srcURL, err))
			if idx+1 < len(b.sourceURLs) {
				log.Printf("[BLOCKLIST] sumber %s gagal (%v), mencoba fallback berikutnya...", srcURL, err)
			}
			continue
		}

		if b.cachePath != "" {
			if err := writeCacheAtomic(b.cachePath, raw); err != nil {
				log.Printf("[BLOCKLIST] peringatan: gagal menyimpan cache ke %s: %v", b.cachePath, err)
			}
		}

		b.mu.Lock()
		b.domains = parsed
		b.mu.Unlock()

		log.Printf("[BLOCKLIST] berhasil menyinkronkan %d domain komunitas dari %s", len(parsed), srcURL)
		return nil
	}

	if len(errs) == 0 {
		return errors.New("tidak ada URL sumber blocklist yang dikonfigurasi")
	}
	return errors.Join(errs...)
}

func (b *Blocklist) fetchAndParse(ctx context.Context, srcURL string) ([]byte, map[string]struct{}, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srcURL, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "FJ-Desktop/0.2.1")

	resp, err := b.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("status HTTP tidak valid: %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxDownloadSize))
	if err != nil {
		return nil, nil, err
	}

	parsed := parseDomainList(bytes.NewReader(raw))
	if len(parsed) == 0 {
		return nil, nil, errors.New("daftar blocklist yang diunduh kosong")
	}
	return raw, parsed, nil
}

// IsBlocked memeriksa apakah domain atau induknya terdaftar pada blocklist komunitas.
func (b *Blocklist) IsBlocked(domain string) bool {
	norm := store.NormalizeDomain(domain)
	if norm == "" {
		return false
	}

	b.mu.RLock()
	defer b.mu.RUnlock()

	cur := norm
	for {
		if _, ok := b.domains[cur]; ok {
			return true
		}
		idx := strings.IndexByte(cur, '.')
		if idx == -1 || idx+1 >= len(cur) {
			return false
		}
		cur = cur[idx+1:]
	}
}

// Count mengembalikan jumlah domain dalam blocklist komunitas di memori.
func (b *Blocklist) Count() int {
	b.mu.RLock()
	defer b.mu.RUnlock()

	return len(b.domains)
}

func (b *Blocklist) needsInitialRefresh() bool {
	if b.cachePath == "" {
		return true
	}
	info, err := os.Stat(b.cachePath)
	if err != nil {
		return true
	}
	return time.Since(info.ModTime()) >= RefreshInterval || b.Count() == 0
}

func (b *Blocklist) loadFromCache() (int, error) {
	f, err := os.Open(b.cachePath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	parsed := parseDomainList(f)
	b.mu.Lock()
	b.domains = parsed
	b.mu.Unlock()
	return len(parsed), nil
}

// parseDomainList mendukung format plain domain, wildcard (*.domain.com),
// hosts (0.0.0.0 domain.com), dan sintaks AdBlock sederhana (||domain.com^).
func parseDomainList(r io.Reader) map[string]struct{} {
	out := make(map[string]struct{})
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		if idx := strings.IndexByte(line, '#'); idx != -1 {
			line = strings.TrimSpace(line[:idx])
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}

		candidate := fields[0]
		if isHostsPrefixIP(candidate) && len(fields) >= 2 {
			candidate = fields[1]
		}
		candidate = strings.TrimPrefix(candidate, "||")
		candidate = strings.TrimPrefix(candidate, "*.")
		if caret := strings.IndexByte(candidate, '^'); caret != -1 {
			candidate = candidate[:caret]
		}

		norm := store.NormalizeDomain(candidate)
		if !isBlockablePublicDomain(norm) {
			continue
		}
		out[norm] = struct{}{}
	}
	return out
}

func isHostsPrefixIP(s string) bool {
	return s == "0.0.0.0" || s == "127.0.0.1" || s == "::" || s == "::1" || s == "255.255.255.255" || strings.HasPrefix(s, "fe80:")
}

func isBlockablePublicDomain(norm string) bool {
	if norm == "" || !strings.Contains(norm, ".") || strings.Contains(norm, "/") {
		return false
	}
	if norm == "localhost.localdomain" || strings.HasSuffix(norm, ".localhost") || strings.HasSuffix(norm, ".local") {
		return false
	}
	if net.ParseIP(norm) != nil {
		return false
	}
	return true
}

func writeCacheAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, "community-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}

	cleanup = false
	return nil
}
