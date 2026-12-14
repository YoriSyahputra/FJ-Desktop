package dns

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/inspector"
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

func (m *mockInspector) InspectPreFlight(_ context.Context, domain string, _ time.Duration) (bool, bool) {
	m.Enqueue(domain)
	return false, false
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

func TestSinkholeCanaryBlocklistAndZeroTTL(t *testing.T) {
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
	if err != nil || respDoH.Rcode != mdns.RcodeNameError {
		t.Fatalf("canary DoH gagal: err=%v rcode=%v", err, respDoH)
	}

	// 2. Domain terblokir di Store (A via UDP & AAAA via TCP)
	qA := new(mdns.Msg)
	qA.SetQuestion("rtp.koislot.homes.", mdns.TypeA)
	respA, _, err := udpClient.Exchange(qA, sinkholeAddr)
	if err != nil || len(respA.Answer) != 1 || respA.Answer[0].(*mdns.A).A.String() != "0.0.0.0" {
		t.Fatalf("A record sinkhole tidak sesuai: err=%v ans=%+v", err, respA)
	}

	qAAAA := new(mdns.Msg)
	qAAAA.SetQuestion("koislot.homes.", mdns.TypeAAAA)
	respAAAA, _, err := tcpClient.Exchange(qAAAA, sinkholeAddr)
	if err != nil || len(respAAAA.Answer) != 1 || respAAAA.Answer[0].(*mdns.AAAA).AAAA.String() != "::" {
		t.Fatalf("AAAA record sinkhole tidak sesuai: err=%v ans=%+v", err, respAAAA)
	}

	// 3. Domain terblokir di Community Blocklist -> 0.0.0.0
	qComm := new(mdns.Msg)
	qComm.SetQuestion("communityjudol.org.", mdns.TypeA)
	respComm, _, err := udpClient.Exchange(qComm, sinkholeAddr)
	if err != nil || len(respComm.Answer) != 1 || respComm.Answer[0].(*mdns.A).A.String() != "0.0.0.0" {
		t.Fatalf("community blocklist gagal: err=%v ans=%+v", err, respComm)
	}

	// 4. Domain yang melewati batas waktu pre-flight -> diteruskan dengan TTL = 0.
	qNew := new(mdns.Msg)
	qNew.SetQuestion("domainbaru.com.", mdns.TypeA)
	respNew, _, err := udpClient.Exchange(qNew, sinkholeAddr)
	if err != nil || len(respNew.Answer) != 1 {
		t.Fatalf("query domain baru gagal: err=%v resp=%+v", err, respNew)
	}
	if gotTTL := respNew.Answer[0].Header().Ttl; gotTTL != 0 {
		t.Fatalf("TTL saat pre-flight timeout = %d, ingin 0", gotTTL)
	}
}

func TestSyncPreFlightBlocksFirstQueryAndSlowFallback(t *testing.T) {
	webSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "judol-instan.site":
			_, _ = w.Write([]byte(`<html><head><title>Slot Gacor Maxwin</title></head><body>RTP Live bonus new member bebas potongan.</body></html>`))
		case "judol-lambat.site":
			time.Sleep(220 * time.Millisecond)
			_, _ = w.Write([]byte(`<html><head><title>Slot Gacor Maxwin</title></head><body>RTP Live bonus new member bebas potongan.</body></html>`))
		default:
			_, _ = w.Write([]byte(`<html><head><title>Situs Aman</title></head><body>Artikel teknologi biasa.</body></html>`))
		}
	}))
	defer webSrv.Close()

	st, err := store.New(filepath.Join(t.TempDir(), "blacklist.json"))
	if err != nil {
		t.Fatalf("gagal membuat store: %v", err)
	}

	insp := inspector.New(st, inspector.WithURLBuilder(func(_ string) []string {
		return []string{webSrv.URL}
	}))
	defer insp.Close()

	upstreamAddr := startMockUpstream(t)
	sinkholeAddr := freeLoopbackAddr(t)

	srv, err := NewServer(sinkholeAddr, st, upstreamAddr)
	if err != nil {
		t.Fatalf("NewServer gagal: %v", err)
	}
	srv.SetInspector(insp)
	srv.SetPreFlightTimeout(100 * time.Millisecond)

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
	<-srv.Ready()

	client := &mdns.Client{Net: "udp", Timeout: 2 * time.Second}

	// A. judol-instan.site selesai < 100ms -> pada query DNS PERTAMA langsung dibalas 0.0.0.0!
	qFast := new(mdns.Msg)
	qFast.SetQuestion("judol-instan.site.", mdns.TypeA)
	respFast, _, err := client.Exchange(qFast, sinkholeAddr)
	if err != nil || len(respFast.Answer) != 1 {
		t.Fatalf("query judol-instan gagal: err=%v resp=%+v", err, respFast)
	}
	if gotIP := respFast.Answer[0].(*mdns.A).A.String(); gotIP != "0.0.0.0" {
		t.Fatalf("query pertama judol-instan seharusnya langsung 0.0.0.0, malah dapat %s", gotIP)
	}

	// B. judol-lambat.site melebihi 100ms -> query pertama dapat IP upstream dengan TTL=0, lalu query kedua langsung 0.0.0.0.
	qSlow := new(mdns.Msg)
	qSlow.SetQuestion("judol-lambat.site.", mdns.TypeA)
	respSlow1, _, err := client.Exchange(qSlow, sinkholeAddr)
	if err != nil || len(respSlow1.Answer) != 1 {
		t.Fatalf("query pertama judol-lambat gagal: err=%v resp=%+v", err, respSlow1)
	}
	if gotTTL := respSlow1.Answer[0].Header().Ttl; gotTTL != 0 {
		t.Fatalf("TTL judol-lambat saat melewati pre-flight = %d, ingin 0", gotTTL)
	}

	// Tunggu probe background merampungkan pemindaian (~150ms sisa), lalu query ulang (setara Ctrl+R).
	deadline := time.Now().Add(2 * time.Second)
	for !st.IsBlocked("judol-lambat.site") {
		if time.Now().After(deadline) {
			t.Fatal("timeout menunggu background inspector memblokir judol-lambat.site")
		}
		time.Sleep(20 * time.Millisecond)
	}

	respSlow2, _, err := client.Exchange(qSlow, sinkholeAddr)
	if err != nil || len(respSlow2.Answer) != 1 {
		t.Fatalf("query kedua judol-lambat gagal: err=%v resp=%+v", err, respSlow2)
	}
	if gotIP := respSlow2.Answer[0].(*mdns.A).A.String(); gotIP != "0.0.0.0" {
		t.Fatalf("query kedua judol-lambat seharusnya 0.0.0.0, dapat %s", gotIP)
	}
}
