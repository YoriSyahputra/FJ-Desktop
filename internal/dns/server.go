package dns

import (
	"context"
	"errors"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
	mdns "github.com/miekg/dns"
)

const DefaultAddr = "127.0.0.1:5353"

var defaultUpstreams = []string{
	"1.1.1.1:53",
	"8.8.8.8:53",
}

// Server menjalankan Local DNS Sinkhole (UDP & TCP) yang memblokir domain
// di Store dan meneruskan domain aman ke upstream DNS resolver.
type Server struct {
	addr      string
	store     *store.Store
	upstreams []string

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
		addr:      addr,
		store:     s,
		upstreams: ups,
		udpClient: &mdns.Client{Net: "udp", Timeout: 3 * time.Second},
		tcpClient: &mdns.Client{Net: "tcp", Timeout: 3 * time.Second},
		readyCh:   make(chan struct{}),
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

// ServeDNS memproses setiap query DNS: sinkhole jika domain terblokir,
// atau teruskan ke upstream jika aman.
func (s *Server) ServeDNS(w mdns.ResponseWriter, r *mdns.Msg) {
	if len(r.Question) == 0 {
		msg := new(mdns.Msg)
		msg.SetRcode(r, mdns.RcodeFormatError)
		_ = w.WriteMsg(msg)
		return
	}

	q := r.Question[0]
	if s.store.IsBlocked(q.Name) {
		qtypeStr := mdns.TypeToString[q.Qtype]
		if qtypeStr == "" {
			qtypeStr = "OTHER"
		}
		log.Printf("[BLOCKED] %s (%s)", store.NormalizeDomain(q.Name), qtypeStr)

		msg := buildSinkholeReply(r, q)
		_ = w.WriteMsg(msg)
		return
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

	resp.Id = r.Id
	_ = w.WriteMsg(resp)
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
