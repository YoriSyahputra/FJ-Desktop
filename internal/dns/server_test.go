package dns

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
	mdns "github.com/miekg/dns"
)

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
						Ttl:    120,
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

func TestSinkholeAndForwarding(t *testing.T) {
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

	// Uji fallback: upstream pertama mati, upstream kedua hidup.
	srv, err := NewServer(sinkholeAddr, st, deadUpstream, liveUpstream)
	if err != nil {
		t.Fatalf("NewServer gagal: %v", err)
	}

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

	// 1. Domain terblokir (A via UDP) -> 0.0.0.0
	qA := new(mdns.Msg)
	qA.SetQuestion("rtp.koislot.homes.", mdns.TypeA)
	respA, _, err := udpClient.Exchange(qA, sinkholeAddr)
	if err != nil {
		t.Fatalf("query A gagal: %v", err)
	}
	if len(respA.Answer) != 1 {
		t.Fatalf("jumlah answer A = %d, ingin 1", len(respA.Answer))
	}
	if got := respA.Answer[0].(*mdns.A).A.String(); got != "0.0.0.0" {
		t.Fatalf("A record = %s, ingin 0.0.0.0", got)
	}

	// 2. Domain terblokir (AAAA via TCP) -> ::
	qAAAA := new(mdns.Msg)
	qAAAA.SetQuestion("koislot.homes.", mdns.TypeAAAA)
	respAAAA, _, err := tcpClient.Exchange(qAAAA, sinkholeAddr)
	if err != nil {
		t.Fatalf("query AAAA via TCP gagal: %v", err)
	}
	if len(respAAAA.Answer) != 1 {
		t.Fatalf("jumlah answer AAAA = %d, ingin 1", len(respAAAA.Answer))
	}
	if got := respAAAA.Answer[0].(*mdns.AAAA).AAAA.String(); got != "::" {
		t.Fatalf("AAAA record = %s, ingin ::", got)
	}

	// 3. Domain terblokir (TXT) -> NXDOMAIN
	qTXT := new(mdns.Msg)
	qTXT.SetQuestion("koislot.homes.", mdns.TypeTXT)
	respTXT, _, err := udpClient.Exchange(qTXT, sinkholeAddr)
	if err != nil {
		t.Fatalf("query TXT gagal: %v", err)
	}
	if respTXT.Rcode != mdns.RcodeNameError {
		t.Fatalf("TXT rcode = %d, ingin NXDOMAIN (%d)", respTXT.Rcode, mdns.RcodeNameError)
	}

	// 4. Domain aman -> diteruskan ke fallback upstream (93.184.216.34)
	qSafe := new(mdns.Msg)
	qSafe.SetQuestion("example.com.", mdns.TypeA)
	respSafe, _, err := udpClient.Exchange(qSafe, sinkholeAddr)
	if err != nil {
		t.Fatalf("query domain aman gagal: %v", err)
	}
	if len(respSafe.Answer) != 1 {
		t.Fatalf("jumlah answer domain aman = %d, ingin 1", len(respSafe.Answer))
	}
	if got := respSafe.Answer[0].(*mdns.A).A.String(); got != "93.184.216.34" {
		t.Fatalf("upstream A record = %s, ingin 93.184.216.34", got)
	}
}
