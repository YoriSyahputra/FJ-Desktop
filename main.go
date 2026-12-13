package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/YoriSyahputra/FJ-Desktop/internal/api"
	dnsserver "github.com/YoriSyahputra/FJ-Desktop/internal/dns"
	"github.com/YoriSyahputra/FJ-Desktop/internal/store"
)

func main() {
	dnsAddr := flag.String("dns-addr", dnsserver.DefaultAddr, "alamat listen DNS sinkhole (UDP & TCP)")
	apiAddr := flag.String("api-addr", api.DefaultAddr, "alamat listen Local HTTP API")
	dataPath := flag.String("data", "data/blacklist.json", "lokasi file database JSON blacklist")
	flag.Parse()

	st, err := store.New(*dataPath)
	if err != nil {
		log.Fatalf("gagal memuat store (%s): %v", *dataPath, err)
	}

	apiSrv, err := api.NewServer(*apiAddr, st)
	if err != nil {
		log.Fatalf("gagal menginisialisasi HTTP API (%s): %v", *apiAddr, err)
	}

	dnsSrv, err := dnsserver.NewServer(*dnsAddr, st)
	if err != nil {
		log.Fatalf("gagal menginisialisasi DNS server (%s): %v", *dnsAddr, err)
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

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

	// Jalankan Local HTTP API di goroutine terpisah.
	wg.Add(1)
	go func() {
		defer wg.Done()
		log.Printf("[API] listening HTTP pada http://%s", *apiAddr)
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

	wg.Wait()
	log.Println("[MAIN] FJ-Desktop berhenti dengan bersih.")
}
