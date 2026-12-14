package dns

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/inspector"
	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
	mdns "github.com/miekg/dns"
)

const (
	DefaultAddr             = "127.0.0.1:5353"
	DefaultPreFlightTimeout = 1200 * time.Millisecond
	canaryDoHDomain         = "use-application-dns.net"
	zeroInspectTTL          = 0
)

var defaultUpstreams = []string{
	"1.1.1.1:53",
	"8.8.8.8:53",
}

// BlockChecker memeriksa apakah suatu domain terdaftar di blocklist eksternal/komunitas.
type BlockChecker interface {
	IsBlocked(domain string) bool
}

// DomainInspector menangani pemindaian pre-flight sinkron terbatas (1.2s) dan background (3s) untuk domain baru.
type DomainInspector interface {
	Enqueue(domain string) bool
	IsSafe(domain string) bool
	InspectPreFlight(ctx context.Context, domain string, maxWait time.Duration) (blocked bool, completed bool)
}

// UnverifiedChecker opsional diimplementasikan oleh inspector untuk menandai domain yang tertahan WAF/challenge.
type UnverifiedChecker interface {
	IsUnverified(domain string) bool
}

// Server menjalankan Local DNS Sinkhole (UDP & TCP) dengan Canary Anti-DoH,
// pengecekan Store & Community Blocklist, serta Bounded Synchronous Pre-Flight Inspector.
type Server struct {
	addr             string
	store            *store.Store
	blocklist        BlockChecker
	inspector        DomainInspector
	correlation      *correlationTracker
	upstreams        []string
	preFlightTimeout time.Duration

	udpServer *mdns.Server
	tcpServer *mdns.Server
	udpClient *mdns.Client
	tcpClient *mdns.Client

	readyCh chan struct{}
}

// NewServer membuat instance DNS Sinkhole untuk UDP dan TCP pada addr.
// Jika upstreams kosong, server menggunakan 1.1.1.1:53 dengan fallback 8.8.8.8:53.
func NewServer(addr string, s *store.Store, upstreams ...string) (*Server, error) {
	if s == nil {
		return nil, errors.New("store tidak boleh nil")
	}
	if strings.TrimSpace(addr) == "" {
		addr = DefaultAddr
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return nil, err
	}

	ups := defaultUpstreams
	if len(upstreams) > 0 {
		ups = append([]string(nil), upstreams...)
	}

	srv := &Server{
		addr:             addr,
		store:            s,
		correlation:      newCorrelationTracker(defaultCorrelationWindow),
		upstreams:        ups,
		preFlightTimeout: DefaultPreFlightTimeout,
		udpClient:        &mdns.Client{Net: "udp", Timeout: 3 * time.Second},
		tcpClient:        &mdns.Client{Net: "tcp", Timeout: 3 * time.Second},
		readyCh:          make(chan struct{}),
	}

	var startedWg sync.WaitGroup
	startedWg.Add(2)
	var udpOnce, tcpOnce sync.Once

	srv.udpServer = &mdns.Server{
		Addr:    addr,
		Net:     "udp",
		Handler: srv,
		NotifyStartedFunc: func() {
			udpOnce.Do(startedWg.Done)
		},
	}
	srv.tcpServer = &mdns.Server{
		Addr:    addr,
		Net:     "tcp",
		Handler: srv,
		NotifyStartedFunc: func() {
			tcpOnce.Do(startedWg.Done)
		},
	}

	go func() {
		startedWg.Wait()
		close(srv.readyCh)
	}()

	return srv, nil
}

// SetBlocklist memasang sumber blocklist komunitas pada DNS server.
func (s *Server) SetBlocklist(bl BlockChecker) {
	s.blocklist = bl
}

// SetInspector memasang worker inspector pada DNS server.
func (s *Server) SetInspector(insp DomainInspector) {
	s.inspector = insp
}

// SetPreFlightTimeout mengubah batas tunggu maksimum pre-flight sinkron (default 1.2 detik).
func (s *Server) SetPreFlightTimeout(d time.Duration) {
	if d > 0 {
		s.preFlightTimeout = d
	}
}

// Ready mengembalikan channel yang tertutup saat listener UDP dan TCP siap menerima query.
func (s *Server) Ready() <-chan struct{} {
	return s.readyCh
}

// ListenAndServe menjalankan listener DNS UDP dan TCP secara paralel.
func (s *Server) ListenAndServe() error {
	errCh := make(chan error, 2)

	go func() {
		errCh <- s.udpServer.ListenAndServe()
	}()
	go func() {
		errCh <- s.tcpServer.ListenAndServe()
	}()

	firstErr := <-errCh
	if firstErr != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
		<-errCh
		return firstErr
	}

	return <-errCh
}

// Shutdown menghentikan listener DNS UDP dan TCP secara graceful.
func (s *Server) Shutdown(ctx context.Context) error {
	errUDP := s.udpServer.ShutdownContext(ctx)
	errTCP := s.tcpServer.ShutdownContext(ctx)
	return errors.Join(errUDP, errTCP)
}

// ServeDNS memproses query DNS:
// 1. Canary Anti-DoH Firefox (use-application-dns.net -> NXDOMAIN)
// 2. Whitelist -> Store Blacklist -> Community Blocklist
// 3. Forward upstream + Bounded Synchronous Pre-Flight (maks 1.2s) untuk domain web baru:
//   - Jika terdeteksi judol dalam <= 1.2s: langsung balas sinkhole 0.0.0.0 / :: seketika.
//   - Jika melebihi 1.2s: balas jawaban upstream dengan TTL = 0 sambil lanjut inspeksi di background.
func (s *Server) ServeDNS(w mdns.ResponseWriter, r *mdns.Msg) {
	if len(r.Question) == 0 {
		msg := new(mdns.Msg)
		msg.SetRcode(r, mdns.RcodeFormatError)
		_ = w.WriteMsg(msg)
		return
	}

	q := r.Question[0]
	norm := store.NormalizeDomain(q.Name)

	// Balas NXDOMAIN pada canary domain Firefox agar browser menonaktifkan DoH dan patuh ke DNS lokal.
	if norm == canaryDoHDomain || strings.HasSuffix(norm, "."+canaryDoHDomain) {
		msg := new(mdns.Msg)
		msg.SetRcode(r, mdns.RcodeNameError)
		msg.Authoritative = true
		_ = w.WriteMsg(msg)
		return
	}

	whitelisted := s.store.IsWhitelisted(norm)
	if !whitelisted {
		if s.store.IsBlocked(norm) {
			s.handleBlocked(w, r, q, norm, "dns", "local blacklist")
			return
		}
		if prefix, isInfra := inspector.MatchJudolInfraPrefix(norm); isInfra {
			s.handleBlockedNoWrite(q, norm, "judol-infra", fmt.Sprintf("judol backend infra (%s)", prefix))
			s.correlateJudolInfra(norm)
			_ = w.WriteMsg(buildSinkholeReply(r, q))
			return
		}
		if s.blocklist != nil && s.blocklist.IsBlocked(norm) {
			s.handleBlocked(w, r, q, norm, "blocklist", "community blocklist")
			return
		}
		if isWebQueryType(q.Qtype) {
			s.correlation.Record(norm)
		}
	}

	useTCP := false
	if addr := w.RemoteAddr(); addr != nil && strings.HasPrefix(addr.Network(), "tcp") {
		useTCP = true
	}

	resp, err := s.forwardQuery(r, useTCP)
	if err != nil {
		msg := new(mdns.Msg)
		msg.SetRcode(r, mdns.RcodeServerFailure)
		_ = w.WriteMsg(msg)
		return
	}

	if !whitelisted && s.inspector != nil && !s.inspector.IsSafe(norm) && resp.Rcode == mdns.RcodeSuccess {
		if isWebQueryType(q.Qtype) {
			blocked, completed := s.inspector.InspectPreFlight(context.Background(), norm, s.preFlightTimeout)
			if blocked || s.store.IsBlocked(norm) {
				// Inspector sudah mencatat & menyiarkan event SSE; langsung kirim balasan sinkhole tanpa mengirim IP asli.
				qtypeStr := mdns.TypeToString[q.Qtype]
				if qtypeStr == "" {
					qtypeStr = "OTHER"
				}
				log.Printf("[BLOCKED] %s (%s) [pre-flight]", norm, qtypeStr)
				_ = w.WriteMsg(buildSinkholeReply(r, q))
				return
			}
			// Jika melewati 1.2 detik atau belum masuk safeCache (misal situs resmi terinjeksi), paksa TTL = 0.
			if !completed || !s.inspector.IsSafe(norm) {
				capResponseTTL(resp, zeroInspectTTL)
			}
		} else {
			capResponseTTL(resp, zeroInspectTTL)
			s.inspector.Enqueue(norm)
		}
	}

	resp.Id = r.Id
	_ = w.WriteMsg(resp)
}

func isWebQueryType(qtype uint16) bool {
	return qtype == mdns.TypeA || qtype == mdns.TypeAAAA || qtype == mdns.TypeHTTPS
}

func (s *Server) handleBlocked(w mdns.ResponseWriter, r *mdns.Msg, q mdns.Question, norm, source, reason string) {
	s.handleBlockedNoWrite(q, norm, source, reason)
	msg := buildSinkholeReply(r, q)
	_ = w.WriteMsg(msg)
}

func (s *Server) handleBlockedNoWrite(q mdns.Question, norm, source, reason string) {
	qtypeStr := mdns.TypeToString[q.Qtype]
	if qtypeStr == "" {
		qtypeStr = "OTHER"
	}
	log.Printf("[BLOCKED] %s (%s) [%s]", norm, qtypeStr, source)
	s.store.RecordBlock(norm, source, reason)
}

// correlateJudolInfra mengaitkan query API judol dengan domain web yang diakses dalam 5 detik terakhir.
func (s *Server) correlateJudolInfra(infraDomain string) {
	if s.correlation == nil {
		return
	}

	var isUnverifiedFn func(string) bool
	var isSafeFn func(string) bool
	if s.inspector != nil {
		isSafeFn = s.inspector.IsSafe
		if uc, ok := s.inspector.(UnverifiedChecker); ok {
			isUnverifiedFn = uc.IsUnverified
		}
	}

	candidate, ok := s.correlation.PickCandidate(isUnverifiedFn, isSafeFn)
	if !ok {
		return
	}
	if s.store.IsWhitelisted(candidate) {
		return
	}

	if inspector.IsProtectedOfficialDomain(candidate) {
		if s.correlation.shouldEmitOfficialAlert(candidate) {
			reason := fmt.Sprintf("Situs resmi terindikasi injeksi: memicu API judol (%s)", infraDomain)
			log.Printf("[CORRELATION] peringatan situs resmi domain=%s infra=%s", candidate, infraDomain)
			s.store.RecordBlock(candidate, "compromised-official", reason)
		}
		return
	}

	if s.store.IsBlocked(candidate) {
		return
	}

	reason := fmt.Sprintf("DNS correlation: memicu API judol (%s)", infraDomain)
	if err := s.store.AddDomain(candidate); err != nil {
		log.Printf("[CORRELATION] gagal menambah blacklist domain=%s: %v", candidate, err)
		return
	}
	log.Printf("[CORRELATION] blokir otomatis domain=%s infra=%s", candidate, infraDomain)
	s.store.RecordBlock(candidate, "dns-correlation", reason)
}

// buildSinkholeReply menyusun balasan 0.0.0.0 untuk A, :: untuk AAAA, dan NXDOMAIN untuk tipe lain.
func buildSinkholeReply(r *mdns.Msg, q mdns.Question) *mdns.Msg {
	msg := new(mdns.Msg)
	msg.SetReply(r)
	msg.Authoritative = true

	switch q.Qtype {
	case mdns.TypeA:
		msg.Answer = append(msg.Answer, &mdns.A{
			Hdr: mdns.RR_Header{
				Name:   q.Name,
				Rrtype: mdns.TypeA,
				Class:  mdns.ClassINET,
				Ttl:    60,
			},
			A: net.IPv4zero,
		})
	case mdns.TypeAAAA:
		msg.Answer = append(msg.Answer, &mdns.AAAA{
			Hdr: mdns.RR_Header{
				Name:   q.Name,
				Rrtype: mdns.TypeAAAA,
				Class:  mdns.ClassINET,
				Ttl:    60,
			},
			AAAA: net.IPv6zero,
		})
	default:
		msg.SetRcode(r, mdns.RcodeNameError)
	}

	return msg
}

func capResponseTTL(msg *mdns.Msg, maxTTL uint32) {
	for _, rr := range msg.Answer {
		if hdr := rr.Header(); hdr != nil && hdr.Ttl > maxTTL {
			hdr.Ttl = maxTTL
		}
	}
	for _, rr := range msg.Ns {
		if hdr := rr.Header(); hdr != nil && hdr.Ttl > maxTTL {
			hdr.Ttl = maxTTL
		}
	}
	for _, rr := range msg.Extra {
		if hdr := rr.Header(); hdr != nil && hdr.Rrtype != mdns.TypeOPT && hdr.Ttl > maxTTL {
			hdr.Ttl = maxTTL
		}
	}
}

// forwardQuery meneruskan query ke daftar upstream secara berurutan (fallback jika upstream pertama gagal).
func (s *Server) forwardQuery(r *mdns.Msg, useTCP bool) (*mdns.Msg, error) {
	client := s.udpClient
	if useTCP {
		client = s.tcpClient
	}

	var lastErr error
	for _, upstream := range s.upstreams {
		resp, _, err := client.Exchange(r, upstream)
		if err != nil || resp == nil {
			lastErr = err
			continue
		}

		// Jika balasan UDP terpotong (TC bit), ulangi lewat TCP ke upstream yang sama.
		if !useTCP && resp.Truncated {
			tcpResp, _, tcpErr := s.tcpClient.Exchange(r, upstream)
			if tcpErr == nil && tcpResp != nil {
				return tcpResp, nil
			}
		}

		return resp, nil
	}

	if lastErr == nil {
		lastErr = errors.New("semua upstream DNS gagal merespons")
	}
	return nil, lastErr
}
