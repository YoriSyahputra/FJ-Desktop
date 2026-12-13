# SPEC.md — FJ-Desktop (Multi-OS DNS Sinkhole + Browser Sensor)

## Tujuan

Aplikasi daemon ringan berbasis Go untuk Linux (.deb / Arch), Windows (.exe), dan macOS yang memblokir situs judi online (judol) secara permanen di semua browser menggunakan kombinasi Local DNS Sinkhole dan laporan heuristik real-time dari browser.

## Coding Rules for AI

- Jangan generate seluruh proyek sekaligus. Kerjakan HANYA fase yang sedang diminta.
- Sebelum menulis kode, jelaskan singkat alur data antar-file yang akan dibuat atau diubah.
- Gunakan standard library Go sebisa mungkin; untuk DNS gunakan `github.com/miekg/dns`.
- Pisahkan core logic (cross-platform Go) dari konfigurasi/script spesifik OS.
- Beri komentar singkat berbahasa Indonesia hanya pada logika penting (bukan di setiap baris).
- Jangan menyentuh atau menimpa `assets/logo.svg` dan `README.md` kecuali diminta.

## Struktur Folder

FJ-Desktop/
├── SPEC.md
├── README.md
├── assets/
│ └── logo.svg # Logo vektor tangan & rambu larangan judol
├── go.mod
├── main.go # Entry point: jalankan DNS Server & HTTP API paralel + graceful shutdown
├── internal/
│ ├── store/
│ │ ├── store.go # Thread-safe blacklist & whitelist (sync ke data/blacklist.json)
│ │ └── store_test.go # Unit test untuk store & matching subdomain
│ ├── api/
│ │ └── server.go # Local HTTP API (127.0.0.1:8787) untuk terima laporan sensor
│ └── dns/
│ └── server.go # Local DNS Sinkhole (UDP/TCP) + upstream forwarder (1.1.1.1:53)
├── sensor/
│ └── userscript.js # Browser sensor Tampermonkey (heuristik + lapor ke API via GM_xmlhttpRequest)
├── packaging/
│ ├── linux-deb/ # systemd unit + struktur build .deb
│ ├── linux-arch/ # PKGBUILD untuk Arch Linux
│ ├── windows/ # PowerShell setup DNS & Windows Service
│ └── macos/ # launchd .plist + script networksetup
├── .github/
│ └── workflows/
│ └── release.yml # Cross-compile otomatis Linux/Windows/macOS
└── data/
└── blacklist.json # Database domain permanen

## Spesifikasi Teknis Modul

1. **Store (`internal/store`)**:
   - Simpan `blacklist` & `whitelist` dalam `map[string]bool` di memori, dilindungi `sync.RWMutex`.
   - Normalisasi domain: lowercase, hapus prefix `www.`, hapus trailing dot (`.`) dari query DNS.
   - `IsBlocked(domain)` harus mengembalikan `true` jika domain persis cocok ATAU merupakan subdomain dari domain di blacklist (misal `rtp.koislot.homes` terblokir jika `koislot.homes` ada di blacklist).
   - Whitelist selalu menang atas blacklist.
   - Setiap `AddDomain` / `RemoveDomain` otomatis menulis ulang `data/blacklist.json` secara atomic (tulis ke file temp lalu rename).

2. **Local HTTP API (`internal/api`)**:
   - Bind khusus ke `127.0.0.1:8787` (tidak boleh exposed ke `0.0.0.0`).
   - Endpoints:
     - `GET /api/health` -> `{"status":"ok"}`
     - `GET /api/blacklist` -> kembalikan array JSON domain terblokir.
     - `POST /api/block` -> body `{"domain":"contoh.site","reason":"domain:bet88, togel"}` -> tambah ke store.
     - `DELETE /api/blacklist?domain=contoh.site` -> hapus domain dari store.

3. **DNS Sinkhole (`internal/dns`)**:
   - Listen UDP & TCP dengan flag `-dns-addr` (default `127.0.0.1:5353` saat dev agar tidak butuh root, bisa diubah ke `127.0.0.1:53` saat production).
   - Cek `store.IsBlocked(qname)`:
     - Jika diblokir: balas `0.0.0.0` untuk record `A`, `::` untuk record `AAAA`, atau `NXDOMAIN` untuk tipe lain.
     - Jika aman: teruskan ke upstream (`1.1.1.1:53` dan fallback `8.8.8.8:53`).

4. **Browser Sensor (`sensor/userscript.js`)**:
   - Berbasis logika v2.1 (domain score + coreKeywords + pageKeywords + `<meta description>` + `img/amp-img alt` + MutationObserver + lock overlay).
   - Gunakan `@grant GM_xmlhttpRequest` dan `@connect 127.0.0.1` untuk mengirim `POST http://127.0.0.1:8787/api/block` saat skor >= 3, agar aman dari blokir Mixed Content (HTTPS -> HTTP) dan CORS.

## Tahapan Pengerjaan (Phases)

- **Fase 0:** Setup repo GitHub (`gh repo create`), inisialisasi `go.mod`, dan buat kerangka folder kosong.
- **Fase 1:** Implementasi `internal/store/store.go` + `store_test.go`.
- **Fase 2:** Implementasi `internal/api/server.go` + tes `curl`.
- **Fase 3:** Implementasi `internal/dns/server.go` + `main.go` + tes `dig`.
- **Fase 4:** Buat `sensor/userscript.js` yang terhubung ke Local API.
- **Fase 5:** Buat packaging multi-OS (`linux-deb`, `linux-arch`, `windows`, `macos`) + `.github/workflows/release.yml`.
