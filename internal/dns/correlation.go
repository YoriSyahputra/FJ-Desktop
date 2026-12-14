package dns

import (
	"sync"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/inspector"
	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
)

const (
	defaultCorrelationWindow   = 5 * time.Second
	officialAlertCooldownLocal = 5 * time.Minute
)

// correlationTracker mencatat domain web kandidat non-whitelist dalam jendela waktu singkat (5 detik)
// untuk menghubungkan query API backend judol dengan halaman web pemicunya.
type correlationTracker struct {
	mu               sync.Mutex
	window           time.Duration
	nowFn            func() time.Time
	entries          map[string]time.Time
	officialCooldown map[string]time.Time
}

func newCorrelationTracker(window time.Duration) *correlationTracker {
	if window <= 0 {
		window = defaultCorrelationWindow
	}
	return &correlationTracker{
		window:           window,
		nowFn:            time.Now,
		entries:          make(map[string]time.Time),
		officialCooldown: make(map[string]time.Time),
	}
}

// Record menyimpan domain kandidat web non-whitelist dan memangkas entri yang sudah kedaluwarsa.
func (t *correlationTracker) Record(domain string) {
	norm := store.NormalizeDomain(domain)
	if norm == "" || !inspector.IsWebCandidate(norm) {
		return
	}
	if _, isInfra := inspector.MatchJudolInfraPrefix(norm); isInfra {
		return
	}

	now := t.nowFn()
	t.mu.Lock()
	defer t.mu.Unlock()

	t.pruneLocked(now)
	t.entries[norm] = now
}

// PickCandidate memilih satu kandidat terbaik dalam jendela 5 detik terakhir.
// Prioritas: (1) berstatus unverified/kena challenge WAF, (2) belum terverifikasi aman, (3) paling baru diakses.
func (t *correlationTracker) PickCandidate(isUnverified, isSafe func(string) bool) (string, bool) {
	now := t.nowFn()
	t.mu.Lock()
	defer t.mu.Unlock()

	t.pruneLocked(now)
	if len(t.entries) == 0 {
		return "", false
	}

	bestDomain := ""
	bestRank := -1
	var bestTime time.Time

	for domain, seenAt := range t.entries {
		rank := 0
		if isUnverified != nil && isUnverified(domain) {
			rank = 2
		} else if isSafe == nil || !isSafe(domain) {
			rank = 1
		}

		if rank > bestRank ||
			(rank == bestRank && seenAt.After(bestTime)) ||
			(rank == bestRank && seenAt.Equal(bestTime) && domain < bestDomain) {
			bestDomain = domain
			bestRank = rank
			bestTime = seenAt
		}
	}

	if bestDomain == "" {
		return "", false
	}
	return bestDomain, true
}

func (t *correlationTracker) shouldEmitOfficialAlert(domain string) bool {
	now := t.nowFn()
	t.mu.Lock()
	defer t.mu.Unlock()

	if exp, ok := t.officialCooldown[domain]; ok && now.Before(exp) {
		return false
	}
	t.officialCooldown[domain] = now.Add(officialAlertCooldownLocal)
	return true
}

func (t *correlationTracker) pruneLocked(now time.Time) {
	cutoff := now.Add(-t.window)
	for domain, seenAt := range t.entries {
		if seenAt.Before(cutoff) {
			delete(t.entries, domain)
		}
	}
}
