package dns

import (
	"context"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
	mdns "github.com/miekg/dns"
)

type mockBlocklist struct {
	domains map[string]bool
}

func (m *mockBlocklist) IsBlocked(domain string) bool {
	return m.domains[store.NormalizeDomain(domain)]
}

type mockInspector struct {
	mu       sync.Mutex
	enqueued []string
	safe     map[string]bool
}

func (m *mockInspector) Enqueue(domain string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.enqueued = append(m.enqueued, domain)
	return true
}

func (m *mockInspector) IsSafe(domain string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.safe[domain]
}

func (m *mockInspector) EnqueuedList() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.enqueued))
	copy(out, m.enqueued)
	return out
}

func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	// Cari port yang tersedia baik di TCP maupun UDP pada 127.0.0.1.
	for i := 0; i < 10; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("gagal membuka tcp listener sementara: %v", err)
		}
		addr := ln.Addr().String()
		_ = ln.Close()

		pc, err := net.ListenPacket("udp", addr)
		if err == nil {
			_ = pc.Close()
			return addr
		}
	}
	t.Fatal("gagal menemukan port bebas untuk UDP+TCP")
	return ""
}

func startMockUpstream(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("gagal membuka mock upstream: %v", err)
	}
	addr := pc.LocalAddr().String()

	srv := &mdns.Server{
		PacketConn: pc,
		Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, r *mdns.Msg) {
			msg := new(mdns.Msg)
			msg.SetReply(r)
			if len(r.Question) > 0 && r.Question[0].Qtype == mdns.TypeA {
				msg.Answer = append(msg.Answer, &mdns.A{
					Hdr: mdns.RR_Header{
						Name:   r.Question[0].Name,
						Rrtype: mdns.TypeA,
						Class:  mdns.ClassINET,
						Ttl:    300,
					},
					A: net.ParseIP("93.184.216.34"),
				})
			}
			_ = w.WriteMsg(msg)
		}),
	}

	go func() {
		_ = srv.ActivateAndServe()
	}()
	t.Cleanup(func() {
		_ = srv.Shutdown()
	})
	return addr
}

func TestSinkholeCanaryBlocklistAndShortTTL(t *testing.T) {
	st, err := store.New(filepath.Join(t.TempDir(), "blacklist.json"))
	if err != nil {
		t.Fatalf("gagal membuat store: %v", err)
	}
	if err := st.AddDomain("koislot.homes"); err != nil {
		t.Fatalf("AddDomain gagal: %v", err)
	}

	deadUpstream := freeLoopbackAddr(t)
	liveUpstream := startMockUpstream(t)
	sinkholeAddr := freeLoopbackAddr(t)

	srv, err := NewServer(sinkholeAddr, st, deadUpstream, liveUpstream)
	if err != nil {
		t.Fatalf("NewServer gagal: %v", err)
	}

	bl := &mockBlocklist{domains: map[string]bool{"communityjudol.org": true}}
	insp := &mockInspector{safe: map[string]bool{}}
	srv.SetBlocklist(bl)
	srv.SetInspector(insp)

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		<-errCh
	})

	select {
	case <-srv.Ready():
	case <-time.After(3 * time.Second):
		t.Fatal("timeout menunggu DNS server siap")
	}

	udpClient := &mdns.Client{Net: "udp", Timeout: 2 * time.Second}
	tcpClient := &mdns.Client{Net: "tcp", Timeout: 2 * time.Second}

	// 1. Canary Anti-DoH Firefox -> wajib NXDOMAIN
	qDoH := new(mdns.Msg)
	qDoH.SetQuestion("use-application-dns.net.", mdns.TypeA)
	respDoH, _, err := udpClient.Exchange(qDoH, sinkholeAddr)
	if err != nil {
		t.Fatalf("query canary DoH gagal: %v", err)
	}
	if respDoH.Rcode != mdns.RcodeNameError {
		t.Fatalf("canary DoH rcode = %d, ingin NXDOMAIN (%d)", respDoH.Rcode, mdns.RcodeNameError)
	}

	// 2. Domain terblokir di Store (A via UDP) -> 0.0.0.0
	qA := new(mdns.Msg)
	qA.SetQuestion("rtp.koislot.homes.", mdns.TypeA)
	respA, _, err := udpClient.Exchange(qA, sinkholeAddr)
	if err != nil {
		t.Fatalf("query A gagal: %v", err)
	}
	if len(respA.Answer) != 1 || respA.Answer[0].(*mdns.A).A.String() != "0.0.0.0" {
		t.Fatalf("A record sinkhole tidak sesuai: %+v", respA.Answer)
	}

	// 3. Domain terblokir di Store (AAAA via TCP) -> ::
	qAAAA := new(mdns.Msg)
	qAAAA.SetQuestion("koislot.homes.", mdns.TypeAAAA)
	respAAAA, _, err := tcpClient.Exchange(qAAAA, sinkholeAddr)
	if err != nil {
		t.Fatalf("query AAAA via TCP gagal: %v", err)
	}
	if len(respAAAA.Answer) != 1 || respAAAA.Answer[0].(*mdns.AAAA).AAAA.String() != "::" {
		t.Fatalf("AAAA record sinkhole tidak sesuai: %+v", respAAAA.Answer)
	}

	// 4. Domain terblokir di Community Blocklist -> 0.0.0.0
	qComm := new(mdns.Msg)
	qComm.SetQuestion("communityjudol.org.", mdns.TypeA)
	respComm, _, err := udpClient.Exchange(qComm, sinkholeAddr)
	if err != nil {
		t.Fatalf("query community blocklist gagal: %v", err)
	}
	if len(respComm.Answer) != 1 || respComm.Answer[0].(*mdns.A).A.String() != "0.0.0.0" {
		t.Fatalf("community blocklist seharusnya mengembalikan 0.0.0.0, dapat: %+v", respComm.Answer)
	}

	// 5. Domain baru -> diteruskan ke upstream, TTL dipangkas jadi <= 5 detik, dan masuk antrean Inspector.
	qNew := new(mdns.Msg)
	qNew.SetQuestion("domainbaru.com.", mdns.TypeA)
	respNew, _, err := udpClient.Exchange(qNew, sinkholeAddr)
	if err != nil {
		t.Fatalf("query domain baru gagal: %v", err)
	}
	if len(respNew.Answer) != 1 {
		t.Fatalf("jumlah answer domain baru = %d, ingin 1", len(respNew.Answer))
	}
	if gotIP := respNew.Answer[0].(*mdns.A).A.String(); gotIP != "93.184.216.34" {
		t.Fatalf("upstream A record = %s, ingin 93.184.216.34", gotIP)
	}
	if gotTTL := respNew.Answer[0].Header().Ttl; gotTTL != 5 {
		t.Fatalf("TTL domain baru = %d, ingin dibatasi menjadi 5 detik", gotTTL)
	}

	enq := insp.EnqueuedList()
	if len(enq) != 1 || enq[0] != "domainbaru.com" {
		t.Fatalf("daftar Enqueue Inspector = %v, ingin [domainbaru.com]", enq)
	}
}
