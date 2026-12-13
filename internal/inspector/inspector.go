package inspector

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
	"golang.org/x/net/html"
)

const (
	DefaultWorkers   = 4
	DefaultTimeout   = 3 * time.Second
	MaxBodyBytes     = 256 * 1024
	SafeCacheTTL     = 24 * time.Hour
	ScoreThreshold   = 3
	defaultQueueSize = 256
	browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// BlockChecker memeriksa apakah domain sudah diblokir pada sumber lain (misal blocklist komunitas).
type BlockChecker interface {
	IsBlocked(domain string) bool
}

// Result menyimpan hasil analisis heuristik satu halaman HTML.
type Result struct {
	Score   int
	Reasons []string
}

// Summary merangkum alasan deteksi menjadi satu baris ringkas untuk log dan SSE.
func (r Result) Summary() string {
	if len(r.Reasons) == 0 {
		return "heuristic"
	}
	return strings.Join(r.Reasons, " | ")
}

// Option mengonfigurasi Inspector.
type Option func(*Inspector)

// WithBlocklist menyertakan pengecek blocklist komunitas agar domain yang sudah terblokir tidak dipindai ulang.
func WithBlocklist(bc BlockChecker) Option {
	return func(i *Inspector) {
		i.blocklist = bc
	}
}

// WithHTTPClient mengganti HTTP client bawaan (berguna untuk pengujian).
func WithHTTPClient(c *http.Client) Option {
	return func(i *Inspector) {
		if c != nil {
			i.client = c
		}
	}
}

// WithURLBuilder mengganti fungsi pembuat kandidat URL target untuk setiap domain (berguna untuk httptest.Server).
func WithURLBuilder(fn func(domain string) []string) Option {
	return func(i *Inspector) {
		if fn != nil {
			i.urlBuilder = fn
		}
	}
}

// Inspector memindai domain baru secara asinkron menggunakan worker pool HTTP ringan (tanpa browser/Chromium).
type Inspector struct {
	store      *store.Store
	blocklist  BlockChecker
	client     *http.Client
	timeout    time.Duration
	workers    int
	urlBuilder func(domain string) []string

	mu        sync.RWMutex
	safeCache map[string]time.Time
	inFlight  map[string]struct{}
	closed    bool

	queue  chan string
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// New menjalankan worker pool Inspector (default 4 worker paralel).
func New(st *store.Store, opts ...Option) *Inspector {
	ctx, cancel := context.WithCancel(context.Background())

	insp := &Inspector{
		store:   st,
		timeout: DefaultTimeout,
		workers: DefaultWorkers,
		client: &http.Client{
			Timeout: DefaultTimeout,
		},
		urlBuilder: func(domain string) []string {
			return []string{"https://" + domain, "http://" + domain}
		},
		safeCache: make(map[string]time.Time),
		inFlight:  make(map[string]struct{}),
		queue:     make(chan string, defaultQueueSize),
		ctx:       ctx,
		cancel:    cancel,
	}

	for _, opt := range opts {
		opt(insp)
	}

	for w := 0; w < insp.workers; w++ {
		insp.wg.Add(1)
		go insp.worker()
	}

	return insp
}

// Close menghentikan seluruh worker Inspector secara bersih.
func (i *Inspector) Close() {
	i.mu.Lock()
	if i.closed {
		i.mu.Unlock()
		return
	}
	i.closed = true
	i.cancel()
	close(i.queue)
	i.mu.Unlock()

	i.wg.Wait()
}

// IsSafe memeriksa apakah domain masih berada dalam cache aman 24 jam di memori.
func (i *Inspector) IsSafe(domain string) bool {
	norm := store.NormalizeDomain(domain)
	if norm == "" {
		return false
	}

	i.mu.RLock()
	exp, ok := i.safeCache[norm]
	i.mu.RUnlock()

	return ok && time.Now().Before(exp)
}

// Enqueue memasukkan domain baru ke antrean pemindaian asinkron jika belum terblokir,
// tidak di whitelist, belum terverifikasi aman dalam 24 jam, dan tidak sedang dipindai.
func (i *Inspector) Enqueue(domain string) bool {
	if i.store == nil {
		return false
	}

	norm := store.NormalizeDomain(domain)
	if shouldSkipDomain(norm) {
		return false
	}
	if i.store.IsWhitelisted(norm) || i.store.IsBlocked(norm) {
		return false
	}
	if i.blocklist != nil && i.blocklist.IsBlocked(norm) {
		return false
	}

	now := time.Now()
	i.mu.Lock()
	defer i.mu.Unlock()

	if i.closed {
		return false
	}
	if exp, ok := i.safeCache[norm]; ok {
		if now.Before(exp) {
			return false
		}
		delete(i.safeCache, norm)
	}
	if _, busy := i.inFlight[norm]; busy {
		return false
	}

	i.inFlight[norm] = struct{}{}
	select {
	case i.queue <- norm:
		return true
	default:
		delete(i.inFlight, norm)
		return false
	}
}

func (i *Inspector) worker() {
	defer i.wg.Done()
	for domain := range i.queue {
		i.inspectDomain(domain)
	}
}

func (i *Inspector) inspectDomain(domain string) {
	defer func() {
		i.mu.Lock()
		delete(i.inFlight, domain)
		i.mu.Unlock()
	}()

	if i.ctx.Err() != nil {
		return
	}
	if i.store.IsWhitelisted(domain) || i.store.IsBlocked(domain) {
		return
	}

	body, err := i.fetchHTML(domain)
	if err != nil {
		return
	}

	res := AnalyzeHTML(domain, bytes.NewReader(body))
	if res.Score >= ScoreThreshold {
		reason := fmt.Sprintf("skor=%d (%s)", res.Score, res.Summary())
		if _, err := i.store.BlockDomain(domain, "inspector", reason); err != nil {
			log.Printf("[INSPECTOR] gagal menyimpan blokir domain=%s: %v", domain, err)
			return
		}
		log.Printf("[INSPECTOR] blokir otomatis domain=%s %s", domain, reason)
		return
	}

	i.mu.Lock()
	i.safeCache[domain] = time.Now().Add(SafeCacheTTL)
	i.mu.Unlock()
}

func (i *Inspector) fetchHTML(domain string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(i.ctx, i.timeout)
	defer cancel()

	var lastErr error
	for _, targetURL := range i.urlBuilder(domain) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Host = domain
		req.Header.Set("User-Agent", browserUserAgent)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")

		resp, err := i.client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}

		data, readErr := io.ReadAll(io.LimitReader(resp.Body, MaxBodyBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		return data, nil
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("tidak ada kandidat URL untuk %s", domain)
	}
	return nil, lastErr
}

// AnalyzeHTML mengekstrak title, meta, alt (img/amp-img), src/href (script/link),
// dan teks body HTML, lalu menghitung skor heuristik anti-judol.
func AnalyzeHTML(domain string, r io.Reader) Result {
	norm := store.NormalizeDomain(domain)
	var textParts []string
	var assetURLs []string

	z := html.NewTokenizer(r)
	inScript := false
	inStyle := false

	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}

		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			tn, hasAttr := z.TagName()
			tag := string(tn)

			if tt == html.StartTagToken {
				switch tag {
				case "script":
					inScript = true
				case "style":
					inStyle = true
				}
			}

			if !hasAttr {
				continue
			}

			attrs := readTagAttrs(z)
			switch tag {
			case "meta":
				metaKey := strings.ToLower(attrs["name"] + " " + attrs["property"])
				if content := attrs["content"]; content != "" && isRelevantMeta(metaKey) {
					textParts = append(textParts, content)
				}
			case "img", "amp-img":
				if alt := attrs["alt"]; alt != "" {
					textParts = append(textParts, alt)
				}
			case "script":
				if src := attrs["src"]; src != "" {
					assetURLs = append(assetURLs, src)
				}
			case "link":
				if href := attrs["href"]; href != "" {
					assetURLs = append(assetURLs, href)
				}
			}

		case html.EndTagToken:
			tn, _ := z.TagName()
			switch string(tn) {
			case "script":
				inScript = false
			case "style":
				inStyle = false
			}

		case html.TextToken:
			if !inScript && !inStyle {
				txt := strings.TrimSpace(string(z.Text()))
				if txt != "" {
					textParts = append(textParts, txt)
				}
			}
		}
	}

	score := 0
	var reasons []string

	// 1. DomainKeywords (+2 poin jika segmen domain non-TLD cocok)
	hostBody := stripLastTLD(norm)
	var matchedDomain []string
	for _, kw := range DomainKeywords {
		if strings.Contains(hostBody, kw) {
			matchedDomain = append(matchedDomain, kw)
		}
	}
	if len(matchedDomain) > 0 {
		score += 2
		reasons = append(reasons, "domain:"+joinLimit(matchedDomain, 3))
	}

	// 2. AssetKeywords (+2 poin per kecocokan unik pada URL script/link SPA)
	assetsCombined := strings.ToLower(strings.Join(assetURLs, " "))
	var matchedAssets []string
	for _, kw := range AssetKeywords {
		if strings.Contains(assetsCombined, kw) {
			matchedAssets = append(matchedAssets, kw)
		}
	}
	if len(matchedAssets) > 0 {
		score += 2 * len(matchedAssets)
		reasons = append(reasons, "asset:"+joinLimit(matchedAssets, 3))
	}

	// Normalisasi spasi ganda/newline agar frasa multi-kata selalu cocok akurat.
	normalizedText := strings.Join(strings.Fields(strings.ToLower(strings.Join(textParts, " "))), " ")

	// 3. CoreKeywords (+1 poin per kecocokan unik)
	var matchedCore []string
	for _, kw := range CoreKeywords {
		if strings.Contains(normalizedText, kw) {
			matchedCore = append(matchedCore, kw)
		}
	}
	if len(matchedCore) > 0 {
		score += len(matchedCore)
		reasons = append(reasons, "core:"+joinLimit(matchedCore, 4))
	}

	// 4. PageKeywords (+1 poin per kecocokan unik)
	var matchedPage []string
	for _, kw := range PageKeywords {
		if strings.Contains(normalizedText, kw) {
			matchedPage = append(matchedPage, kw)
		}
	}
	if len(matchedPage) > 0 {
		score += len(matchedPage)
		reasons = append(reasons, "page:"+joinLimit(matchedPage, 4))
	}

	return Result{
		Score:   score,
		Reasons: reasons,
	}
}

func readTagAttrs(z *html.Tokenizer) map[string]string {
	attrs := make(map[string]string, 4)
	for {
		k, v, more := z.TagAttr()
		if len(k) > 0 {
			attrs[strings.ToLower(string(k))] = string(v)
		}
		if !more {
			break
		}
	}
	return attrs
}

func isRelevantMeta(metaKey string) bool {
	return strings.Contains(metaKey, "description") ||
		strings.Contains(metaKey, "keywords") ||
		strings.Contains(metaKey, "title") ||
		strings.Contains(metaKey, "site_name")
}

func stripLastTLD(domain string) string {
	idx := strings.LastIndexByte(domain, '.')
	if idx <= 0 {
		return domain
	}
	return domain[:idx]
}

func joinLimit(items []string, limit int) string {
	if len(items) > limit {
		items = items[:limit]
	}
	return strings.Join(items, ",")
}

func shouldSkipDomain(norm string) bool {
	if norm == "" || norm == "localhost" || strings.HasSuffix(norm, ".localhost") {
		return true
	}
	if norm == "use-application-dns.net" || strings.HasSuffix(norm, ".use-application-dns.net") {
		return true
	}
	if strings.HasSuffix(norm, ".arpa") || strings.HasSuffix(norm, ".local") {
		return true
	}
	if net.ParseIP(norm) != nil {
		return true
	}
	return false
}
