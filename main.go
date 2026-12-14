package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/analytics"
	"github.com/YoriSyahputra/FJ-Desktop/internal/api"
	"github.com/YoriSyahputra/FJ-Desktop/internal/blocklist"
	dnsserver "github.com/YoriSyahputra/FJ-Desktop/internal/dns"
	"github.com/YoriSyahputra/FJ-Desktop/internal/inspector"
	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
)

func main() {
	dnsAddr := flag.String("dns-addr", dnsserver.DefaultAddr, "alamat listen DNS sinkhole (UDP & TCP)")
	apiAddr := flag.String("api-addr", api.DefaultAddr, "alamat listen Local HTTP API")
	dataPath := flag.String("data", "data/blacklist.json", "lokasi file database JSON blacklist")
	blocklistURL := flag.String("blocklist-url", blocklist.DefaultURL, "URL sumber daftar blocklist judi komunitas")
	flag.Parse()

	st, err := store.New(*dataPath)
	if err != nil {
		log.Fatalf("gagal memuat store (%s): %v", *dataPath, err)
	}

	analyticsPath := filepath.Join(filepath.Dir(*dataPath), "analytics.json")
	an, err := analytics.New(analyticsPath)
	if err != nil {
		log.Fatalf("gagal memuat analytics (%s): %v", analyticsPath, err)
	}
	st.SetOnBlock(func(ev store.BlockEvent) {
		if ev.Source != "compromised-official" {
			an.RecordNow()
		}
	})

	cachePath := filepath.Join(filepath.Dir(*dataPath), "community_blacklist.txt")
	bl := blocklist.New(cachePath, *blocklistURL)

	insp := inspector.New(st, inspector.WithBlocklist(bl))

	apiSrv, err := api.NewServer(*apiAddr, st)
	if err != nil {
		log.Fatalf("gagal menginisialisasi HTTP API (%s): %v", *apiAddr, err)
	}
	apiSrv.SetBlocklist(bl)
	apiSrv.SetAnalytics(an)

	dnsSrv, err := dnsserver.NewServer(*dnsAddr, st)
	if err != nil {
		log.Fatalf("gagal menginisialisasi DNS server (%s): %v", *dnsAddr, err)
	}
	dnsSrv.SetBlocklist(bl)
	dnsSrv.SetInspector(insp)

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Jalankan sinkronisasi blocklist komunitas di background (tiap 24 jam).
	bl.Start(sigCtx)

	errCh := make(chan error, 2)
	var wg sync.WaitGroup

	// Jalankan Local DNS Sinkhole (UDP & TCP) di goroutine terpisah.
	wg.Add(1)
	go func() {
		defer wg.Done()
		log.Printf("[DNS] listening UDP/TCP pada %s", *dnsAddr)
		if err := dnsSrv.ListenAndServe(); err != nil {
			errCh <- err
		}
	}()

	// Jalankan Local HTTP API + SSE di goroutine terpisah.
	wg.Add(1)
	go func() {
		defer wg.Done()
		log.Printf("[API] listening HTTP/SSE pada http://%s", *apiAddr)
		if err := apiSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-sigCtx.Done():
		log.Println("[MAIN] sinyal berhenti diterima, memulai graceful shutdown...")
	case err := <-errCh:
		log.Printf("[MAIN] komponen berhenti karena error: %v", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := apiSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[API] error saat shutdown: %v", err)
	}
	if err := dnsSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[DNS] error saat shutdown: %v", err)
	}
	insp.Close()
	if err := an.Close(); err != nil {
		log.Printf("[ANALYTICS] error saat flush akhir: %v", err)
	}

	wg.Wait()
	log.Println("[MAIN] FJ-Desktop berhenti dengan bersih.")
}
