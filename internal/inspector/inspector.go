package inspector

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
	"golang.org/x/net/html"
)

const (
	DefaultWorkers        = 4
	DefaultTimeout        = 3 * time.Second
	DefaultPreFlightWait  = 1200 * time.Millisecond
	MaxBodyBytes          = 256 * 1024
	SafeCacheTTL          = 24 * time.Hour
	UnverifiedCacheTTL    = 15 * time.Minute
	OfficialAlertCooldown = 5 * time.Minute
	ScoreThreshold        = 3
	maxRedirectHops       = 5
	compromisedReason     = "Situs resmi terindikasi injeksi judol (tidak diblokir permanen otomatis)"
	browserUserAgent      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	googleReferer         = "https://www.google.com/"
	acceptLanguageID      = "id-ID,id;q=0.9,en-US;q=0.8,en;q=0.7"
)

// protectedOfficialSuffixes melindungi domain pemerintahan dan pendidikan agar tidak mati total saat terkena injeksi halaman.
var protectedOfficialSuffixes = []string{
	".go.id",
	".ac.id",
	".sch.id",
	".mil.id",
	".desa.id",
	".gov",
	".edu",
}

// infraSubdomainPrefixes mengecualikan subdomain non-halaman dari penundaan pre-flight DNS sinkron.
var infraSubdomainPrefixes = []string{
	"cdn.", "static.", "img.", "images.", "assets.", "api.", "fonts.",
	"mail.", "smtp.", "imap.", "pop.", "ns1.", "ns2.", "ns3.", "ns4.",
	"dns.", "ntp.", "stun.", "turn.", "ws.", "wss.", "telemetry.", "metrics.",
}

// jsRedirectRe mendeteksi pengalihan halaman berbasis JavaScript inline (window.location / location.href / replace / assign).
var jsRedirectRe = regexp.MustCompile(`(?i)(?:(?:window|document|self|top)\.)?location(?:\.(?:href|replace|assign))?\s*(?:=|\()\s*['"](https?://[^'"\s<>]+)['"]`)

// BlockChecker memeriksa apakah domain sudah diblokir pada sumber lain (misal blocklist komunitas).
type BlockChecker interface {
	IsBlocked(domain string) bool
}

// Result menyimpan hasil analisis heuristik satu halaman HTML beserta target redirect yang ditemukan.
type Result struct {
	Score           int
	Reasons         []string
	RedirectDomains []string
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
			cp := *c
			cp.CheckRedirect = noAutoRedirect
			i.client = &cp
		}
	}
}

// WithURLBuilder mengganti fungsi pembuat kandidat URL target untuk setiap domain (berguna untuk httptest.Server).
func WithURLBuilder(fn func(domain string) []string) Option {
	return func(i *Inspector) {
		if fn != nil {
			i.urlBuilder = fn
			i.customURLBuilder = true
		}
	}
}

type flight struct {
	done    chan struct{}
	blocked bool
}

// Inspector memindai domain baru menggunakan singleflight deduplication,
// mendukung pre-flight DNS sinkron terbatas (1.2s) dan penyelesaian background (3s).
type Inspector struct {
	store            *store.Store
	blocklist        BlockChecker
	client           *http.Client
	timeout          time.Duration
	workers          int
	urlBuilder       func(domain string) []string
	customURLBuilder bool

	mu                 sync.RWMutex
	safeCache          map[string]time.Time
	unverifiedCache    map[string]time.Time
	officialAlertCache map[string]time.Time
	flights            map[string]*flight
	closed             bool

	sem    chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func noAutoRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

// New membuat instance Inspector dengan batas worker HTTP paralel (default 4 worker).
func New(st *store.Store, opts ...Option) *Inspector {
	ctx, cancel := context.WithCancel(context.Background())

	insp := &Inspector{
		store:   st,
		timeout: DefaultTimeout,
		workers: DefaultWorkers,
		client: &http.Client{
			Timeout:       DefaultTimeout,
			CheckRedirect: noAutoRedirect,
		},
		urlBuilder: func(domain string) []string {
			return []string{"https://" + domain, "http://" + domain}
		},
		safeCache:          make(map[string]time.Time),
		unverifiedCache:    make(map[string]time.Time),
		officialAlertCache: make(map[string]time.Time),
		flights:            make(map[string]*flight),
		ctx:                ctx,
		cancel:             cancel,
	}

	for _, opt := range opts {
		opt(insp)
	}
	insp.sem = make(chan struct{}, insp.workers)

	return insp
}

// Close menghentikan seluruh probe yang sedang berjalan secara bersih.
func (i *Inspector) Close() {
	i.mu.Lock()
	if i.closed {
		i.mu.Unlock()
		return
	}
	i.closed = true
	i.cancel()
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

// IsUnverified memeriksa apakah domain tertahan challenge bot/WAF sehingga belum terverifikasi aman.
func (i *Inspector) IsUnverified(domain string) bool {
	norm := store.NormalizeDomain(domain)
	if norm == "" {
		return false
	}

	i.mu.RLock()
	exp, ok := i.unverifiedCache[norm]
	i.mu.RUnlock()

	return ok && time.Now().Before(exp)
}

// IsProtectedOfficialDomain memeriksa apakah domain berakhiran TLD instansi resmi/pendidikan.
func IsProtectedOfficialDomain(domain string) bool {
	norm := store.NormalizeDomain(domain)
	if norm == "" {
		return false
	}
	for _, suffix := range protectedOfficialSuffixes {
		if strings.HasSuffix(norm, suffix) || norm == strings.TrimPrefix(suffix, ".") {
			return true
		}
	}
	return false
}

// IsWebCandidate menentukan apakah domain layak menjalani pre-flight sinkron sebelum jawaban DNS dikirim.
func IsWebCandidate(domain string) bool {
	norm := store.NormalizeDomain(domain)
	if shouldSkipDomain(norm) {
		return false
	}
	if strings.HasPrefix(norm, "_") || strings.Contains(norm, "._domainkey.") {
		return false
	}
	for _, prefix := range infraSubdomainPrefixes {
		if strings.HasPrefix(norm, prefix) {
			return false
		}
	}
	return true
}

// InspectPreFlight menjalankan atau bergabung ke probe HTTP in-flight untuk domain web baru
// dan menunggu maksimal maxWait (1.2 detik). Jika melebihi maxWait, probe tetap selesai di background.
func (i *Inspector) InspectPreFlight(ctx context.Context, domain string, maxWait time.Duration) (blocked bool, completed bool) {
	if i.store == nil {
		return false, true
	}
	norm := store.NormalizeDomain(domain)
	if !IsWebCandidate(norm) {
		return false, true
	}
	if maxWait <= 0 {
		maxWait = DefaultPreFlightWait
	}

	f, active := i.startOrJoinFlight(norm)
	if !active || f == nil {
		return false, true
	}

	timer := time.NewTimer(maxWait)
	defer timer.Stop()

	select {
	case <-f.done:
		return f.blocked, true
	case <-ctx.Done():
		return false, false
	case <-timer.C:
		return false, false
	}
}

// Enqueue memulai pemindaian asinkron ter-deduplikasi tanpa menahan pemanggil.
func (i *Inspector) Enqueue(domain string) bool {
	if i.store == nil {
		return false
	}
	norm := store.NormalizeDomain(domain)
	if shouldSkipDomain(norm) {
		return false
	}
	_, started := i.startOrJoinFlight(norm)
	return started
}

// startOrJoinFlight menerapkan singleflight per domain agar query DNS paralel (A/AAAA/HTTPS)
// hanya memicu satu HTTP probe ke target.
func (i *Inspector) startOrJoinFlight(norm string) (*flight, bool) {
	if i.store.IsWhitelisted(norm) {
		return nil, false
	}
	if i.store.IsBlocked(norm) || (i.blocklist != nil && i.blocklist.IsBlocked(norm)) {
		done := make(chan struct{})
		close(done)
		return &flight{done: done, blocked: true}, true
	}

	now := time.Now()
	i.mu.Lock()
	defer i.mu.Unlock()

	if i.closed {
		return nil, false
	}
	if exp, ok := i.safeCache[norm]; ok {
		if now.Before(exp) {
			return nil, false
		}
		delete(i.safeCache, norm)
	}
	if existing, ok := i.flights[norm]; ok {
		return existing, true
	}

	f := &flight{done: make(chan struct{})}
	i.flights[norm] = f
	i.wg.Add(1)
	go i.runFlight(norm, f)
	return f, true
}

func (i *Inspector) runFlight(domain string, f *flight) {
	defer i.wg.Done()
	defer func() {
		i.mu.Lock()
		delete(i.flights, domain)
		close(f.done)
		i.mu.Unlock()
	}()

	select {
	case i.sem <- struct{}{}:
		defer func() { <-i.sem }()
	case <-i.ctx.Done():
		return
	}

	if i.ctx.Err() != nil {
		return
	}
	f.blocked = i.inspectAndAct(domain)
}

func (i *Inspector) inspectAndAct(domain string) bool {
	if i.store.IsWhitelisted(domain) {
		return false
	}
	if i.store.IsBlocked(domain) {
		return true
	}

	probeCtx, cancel := context.WithTimeout(i.ctx, i.timeout)
	defer cancel()

	body, httpRedirects, finalDomain, unverified, err := i.fetchWithRedirects(probeCtx, domain)
	if err != nil && len(httpRedirects) == 0 {
		return false
	}

	var res Result
	if len(body) > 0 && !unverified {
		evalDomain := domain
		if finalDomain != "" {
			evalDomain = finalDomain
		}
		res = AnalyzeHTML(evalDomain, bytes.NewReader(body))
		// Sertakan juga skor keyword pada domain asal jika berbeda dari finalDomain.
		if evalDomain != domain {
			if origKws := MatchDomainKeywords(domain); len(origKws) > 0 && len(MatchDomainKeywords(evalDomain)) == 0 {
				res.Score += 2
				res.Reasons = append([]string{"domain:" + joinLimit(origKws, 3)}, res.Reasons...)
			}
		}
	} else if unverified {
		// Tetap nilai keyword domain asal meski halaman tertahan WAF/challenge.
		if origKws := MatchDomainKeywords(domain); len(origKws) > 0 {
			res.Score += 2
			res.Reasons = append(res.Reasons, "domain:"+joinLimit(origKws, 3))
		}
	}

	allRedirects := mergeUniqueDomains(domain, httpRedirects, res.RedirectDomains)
	redirectJudol, blockedTargets := i.evaluateRedirectTargets(probeCtx, domain, finalDomain, body, allRedirects)

	isJudol := res.Score >= ScoreThreshold || redirectJudol
	if !isJudol {
		if unverified {
			// Challenge/WAF terdeteksi: jangan masuk safeCache 24 jam, tandai sebagai unverified.
			i.mu.Lock()
			delete(i.safeCache, domain)
			i.unverifiedCache[domain] = time.Now().Add(UnverifiedCacheTTL)
			i.mu.Unlock()
		} else if len(body) > 0 {
			i.mu.Lock()
			delete(i.unverifiedCache, domain)
			i.safeCache[domain] = time.Now().Add(SafeCacheTTL)
			i.mu.Unlock()
		}
		return false
	}

	i.mu.Lock()
	delete(i.unverifiedCache, domain)
	i.mu.Unlock()

	// Jangan blokir permanen domain resmi (.go.id, .ac.id, dll.) yang terinjeksi; kirim peringatan khusus ke GUI.
	if IsProtectedOfficialDomain(domain) {
		i.emitCompromisedOfficial(domain)
		return false
	}

	reason := fmt.Sprintf("skor=%d (%s)", res.Score, res.Summary())
	if res.Score < ScoreThreshold && len(blockedTargets) > 0 {
		reason = fmt.Sprintf("redirect ke judol (%s)", joinLimit(blockedTargets, 3))
	}

	if _, err := i.store.BlockDomain(domain, "inspector", reason); err != nil {
		log.Printf("[INSPECTOR] gagal menyimpan blokir domain=%s: %v", domain, err)
		return false
	}
	log.Printf("[INSPECTOR] blokir otomatis domain=%s %s", domain, reason)
	return true
}

// evaluateRedirectTargets menilai setiap domain tujuan redirect (HTTP Location, meta refresh, JS location)
// dan langsung memblokir domain tujuan tersebut jika mengandung DomainKeywords atau skor HTML >= 3.
func (i *Inspector) evaluateRedirectTargets(ctx context.Context, originDomain, finalDomain string, finalBody []byte, targets []string) (bool, []string) {
	foundJudol := false
	var blockedTargets []string

	for _, target := range targets {
		if shouldSkipDomain(target) || i.store.IsWhitelisted(target) {
			continue
		}

		targetIsJudol := false
		var targetReason string

		if kws := MatchDomainKeywords(target); len(kws) > 0 {
			targetIsJudol = true
			targetReason = fmt.Sprintf("redirect target domain:%s (dari %s)", joinLimit(kws, 3), originDomain)
		}

		if !targetIsJudol {
			var targetBody []byte
			if target == finalDomain && len(finalBody) > 0 {
				targetBody = finalBody
			} else if ctx.Err() == nil {
				targetBody, _ = i.fetchSingleHTML(ctx, target)
			}
			if len(targetBody) > 0 {
				tRes := AnalyzeHTML(target, bytes.NewReader(targetBody))
				if tRes.Score >= ScoreThreshold {
					targetIsJudol = true
					targetReason = fmt.Sprintf("redirect target skor=%d (%s)", tRes.Score, tRes.Summary())
				}
			}
		}

		if !targetIsJudol {
			continue
		}

		foundJudol = true
		if IsProtectedOfficialDomain(target) {
			i.emitCompromisedOfficial(target)
			continue
		}

		if _, err := i.store.BlockDomain(target, "inspector", targetReason); err == nil {
			log.Printf("[INSPECTOR] blokir domain tujuan redirect=%s %s", target, targetReason)
			blockedTargets = append(blockedTargets, target)
		}
	}

	return foundJudol, blockedTargets
}

func (i *Inspector) emitCompromisedOfficial(domain string) {
	now := time.Now()
	i.mu.Lock()
	if exp, ok := i.officialAlertCache[domain]; ok && now.Before(exp) {
		i.mu.Unlock()
		return
	}
	i.officialAlertCache[domain] = now.Add(OfficialAlertCooldown)
	i.mu.Unlock()

	log.Printf("[INSPECTOR] peringatan situs resmi terindikasi injeksi domain=%s", domain)
	i.store.RecordBlock(domain, "compromised-official", compromisedReason)
}

func setAntiCloakingHeaders(req *http.Request) {
	req.Header.Set("User-Agent", browserUserAgent)
	req.Header.Set("Referer", googleReferer)
	req.Header.Set("Accept-Language", acceptLanguageID)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	// Paksa gzip eksplisit agar CDN/Cloudflare tidak mengirim zstd atau br mentah.
	req.Header.Set("Accept-Encoding", "gzip")
}

// fetchWithRedirects mengirim HTTP GET dengan header anti-cloaking dan mengikuti rantai HTTP 30x secara terkontrol.
func (i *Inspector) fetchWithRedirects(ctx context.Context, domain string) ([]byte, []string, string, bool, error) {
	var lastErr error

	for _, startURL := range i.urlBuilder(domain) {
		curURL := startURL
		curHost := domain
		var redirects []string

		for hop := 0; hop <= maxRedirectHops; hop++ {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, curURL, nil)
			if err != nil {
				lastErr = err
				break
			}
			req.Host = curHost
			setAntiCloakingHeaders(req)

			resp, err := i.client.Do(req)
			if err != nil {
				// Jika sudah menangkap hop redirect sebelumnya namun domain tujuan gagal dihubungi, tetap kembalikan rantai redirect.
				if len(redirects) > 0 {
					return nil, redirects, curHost, false, nil
				}
				lastErr = err
				break
			}

			if isRedirectStatus(resp.StatusCode) {
				loc := strings.TrimSpace(resp.Header.Get("Location"))
				_ = resp.Body.Close()
				if loc == "" || hop == maxRedirectHops {
					return nil, redirects, curHost, false, nil
				}

				nextParsed, parseErr := req.URL.Parse(loc)
				if parseErr != nil {
					return nil, redirects, curHost, false, nil
				}

				nextHost := store.NormalizeDomain(nextParsed.Hostname())
				if nextHost != "" && nextHost != domain && !i.customURLBuilderHostIsLoopback(nextHost) {
					redirects = append(redirects, nextHost)
					curHost = nextHost
				}

				curURL = i.resolveHopURL(nextParsed, curHost)
				continue
			}

			data, readErr := readResponseBody(resp)
			if readErr != nil {
				lastErr = readErr
				break
			}
			unverified := isBotChallengeResponse(resp.StatusCode, resp.Header, data)
			return data, redirects, curHost, unverified, nil
		}
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("gagal mengambil halaman %s", domain)
	}
	return nil, nil, domain, false, lastErr
}

func (i *Inspector) fetchSingleHTML(ctx context.Context, domain string) ([]byte, error) {
	body, _, _, unverified, err := i.fetchWithRedirects(ctx, domain)
	if unverified {
		return nil, err
	}
	return body, err
}

func readResponseBody(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Encoding")), "gzip") {
		gz, err := gzip.NewReader(io.LimitReader(resp.Body, MaxBodyBytes*2))
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		return io.ReadAll(io.LimitReader(gz, MaxBodyBytes))
	}
	return io.ReadAll(io.LimitReader(resp.Body, MaxBodyBytes))
}

// isBotChallengeResponse mendeteksi halaman proteksi anti-bot / WAF (Cloudflare challenge).
func isBotChallengeResponse(statusCode int, headers http.Header, body []byte) bool {
	if strings.Contains(strings.ToLower(headers.Get("cf-mitigated")), "challenge") {
		return true
	}
	if statusCode == http.StatusForbidden || statusCode == http.StatusServiceUnavailable {
		lowerBody := strings.ToLower(string(body))
		if strings.Contains(lowerBody, "just a moment...") ||
			strings.Contains(lowerBody, "cf-browser-verification") ||
			strings.Contains(lowerBody, "challenge-platform") {
			return true
		}
	}
	return false
}

// MatchJudolInfraPrefix memeriksa apakah domain cocok dengan prefiks API backend jaringan judol.
func MatchJudolInfraPrefix(domain string) (string, bool) {
	norm := store.NormalizeDomain(domain)
	if norm == "" {
		return "", false
	}
	for _, prefix := range JudolInfraPrefixes {
		if strings.HasPrefix(norm, prefix) || strings.Contains(norm, "."+prefix) {
			return prefix, true
		}
	}
	return "", false
}

func (i *Inspector) customURLBuilderHostIsLoopback(host string) bool {
	return i.customURLBuilder && (host == "127.0.0.1" || host == "::1" || host == "localhost")
}

func (i *Inspector) resolveHopURL(nextParsed *url.URL, nextHost string) string {
	if i.customURLBuilder && nextHost != "" {
		candidates := i.urlBuilder(nextHost)
		if len(candidates) > 0 {
			if base, err := url.Parse(candidates[0]); err == nil {
				base.Path = nextParsed.Path
				base.RawQuery = nextParsed.RawQuery
				return base.String()
			}
		}
	}
	return nextParsed.String()
}

func isRedirectStatus(code int) bool {
	switch code {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

// MatchDomainKeywords mengembalikan daftar DomainKeywords yang cocok pada bagian host non-TLD.
func MatchDomainKeywords(domain string) []string {
	hostBody := stripLastTLD(store.NormalizeDomain(domain))
	var matched []string
	for _, kw := range DomainKeywords {
		if strings.Contains(hostBody, kw) {
			matched = append(matched, kw)
		}
	}
	return matched
}

// AnalyzeHTML mengekstrak title, meta (termasuk meta refresh), alt (img/amp-img),
// src/href (script/link), inline JS redirect, dan teks HTML, lalu menghitung skor heuristik.
func AnalyzeHTML(domain string, r io.Reader) Result {
	norm := store.NormalizeDomain(domain)
	var textParts []string
	var assetURLs []string
	var redirectDomains []string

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
				if strings.EqualFold(strings.TrimSpace(attrs["http-equiv"]), "refresh") {
					if target := extractMetaRefreshDomain(attrs["content"]); target != "" {
						redirectDomains = append(redirectDomains, target)
					}
				}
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
			rawTxt := string(z.Text())
			if inScript {
				redirectDomains = append(redirectDomains, extractJSRedirectDomains(rawTxt)...)
				continue
			}
			if !inStyle {
				if txt := strings.TrimSpace(rawTxt); txt != "" {
					textParts = append(textParts, txt)
				}
			}
		}
	}

	score := 0
	var reasons []string

	// 1. DomainKeywords (+2 poin jika segmen domain non-TLD cocok)
	matchedDomain := MatchDomainKeywords(norm)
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
		Score:           score,
		Reasons:         reasons,
		RedirectDomains: mergeUniqueDomains(norm, redirectDomains, nil),
	}
}

func extractMetaRefreshDomain(content string) string {
	lower := strings.ToLower(content)
	idx := strings.Index(lower, "url=")
	if idx == -1 {
		return ""
	}
	rawURL := strings.TrimSpace(content[idx+4:])
	if semi := strings.IndexByte(rawURL, ';'); semi != -1 {
		rawURL = rawURL[:semi]
	}
	rawURL = strings.Trim(rawURL, `"' `)
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return store.NormalizeDomain(parsed.Hostname())
}

func extractJSRedirectDomains(script string) []string {
	matches := jsRedirectRe.FindAllStringSubmatch(script, 10)
	if len(matches) == 0 {
		return nil
	}
	var domains []string
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		if parsed, err := url.Parse(m[1]); err == nil {
			if d := store.NormalizeDomain(parsed.Hostname()); d != "" {
				domains = append(domains, d)
			}
		}
	}
	return domains
}

func mergeUniqueDomains(exclude string, listA, listB []string) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, list := range [][]string{listA, listB} {
		for _, raw := range list {
			d := store.NormalizeDomain(raw)
			if d == "" || d == exclude {
				continue
			}
			if _, ok := seen[d]; !ok {
				seen[d] = struct{}{}
				out = append(out, d)
			}
		}
	}
	return out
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
