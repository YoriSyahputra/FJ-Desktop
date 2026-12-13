<div align="center">
  <img src="assets/logo.svg" alt="FJ-Desktop Logo" width="180" />
  <h1>FJ-Desktop (Fuck Judol)</h1>
  <p><strong>Blokir situs judi online (judol) secara permanen di semua browser sekaligus.</strong></p>

  <p>
    <img src="[https://img.shields.io/badge/Go-1.22+-00ADD8?style=flat&logo=go&logoColor=white](https://img.shields.io/badge/Go-1.22+-00ADD8?style=flat&logo=go&logoColor=white)" alt="Go" />
    <img src="[https://img.shields.io/badge/Platform-Linux%20%7C%20Windows%20%7C%20macOS-lightgrey?style=flat](https://img.shields.io/badge/Platform-Linux%20%7C%20Windows%20%7C%20macOS-lightgrey?style=flat)" alt="Platform" />
    <img src="[https://img.shields.io/badge/License-MIT-green?style=flat](https://img.shields.io/badge/License-MIT-green?style=flat)" alt="License" />
  </p>
</div>

---

## Tentang FJ-Desktop

Situs judi online mengganti domain hampir setiap hari, sehingga daftar blokir statis saja selalu ketinggalan. **FJ-Desktop** menggabungkan dua lapis pertahanan:

1. **Browser Sensor (Heuristik Real-Time):** Memindai nama domain, teks halaman, `<meta description>`, hingga atribut `alt` pada banner AMP/SPA, lalu melapor lewat `GM_xmlhttpRequest`.
2. **Local DNS Sinkhole (Go Daemon):** Begitu satu situs judol terdeteksi di satu browser, sensor langsung melaporkannya ke daemon lokal (`127.0.0.1:8787`). Domain tersebut otomatis dikunci permanen di `blacklist.json` dan diputus di level DNS (`0.0.0.0` / `::` / `NXDOMAIN`) untuk **seluruh browser dan aplikasi** di sistem.

## Cara Kerja

```text
[Firefox / Chrome / Brave / Edge]
       │
       ├── 1. Request DNS ──► [Go DNS Sinkhole :53]
       │                         ├── Aman    ──► Forward ke 1.1.1.1 (fallback 8.8.8.8)
       │                         └── Judol   ──► Return 0.0.0.0 / :: (Diblokir)
       │
       └── 2. Situs judol baru terdeteksi oleh Sensor
                                 │
                                 ▼ POST http://127.0.0.1:8787/api/block
                       [Go Local API :8787] ──► Simpan ke data/blacklist.json
```

## Fitur Utama

- **Auto-Blacklist Permanen:** Domain yang tertangkap sekali langsung mati permanen (termasuk seluruh subdomain-nya) di semua browser.
- **Anti-SPA & Anti-AMP:** Tetap menangkap situs modern yang memuat teks lambat atau menyembunyikan promo di dalam gambar banner.
- **Ringan & Aman:** Ditulis dalam Go murni, _thread-safe_, dengan penyimpanan JSON _atomic_ dan API yang hanya bind ke _loopback_ (`127.0.0.1`).
- **Multi-OS Ready:** Satu _core engine_ dengan paket siap pakai untuk Debian/Ubuntu (`.deb`), Arch Linux (`PKGBUILD`), Windows (PowerShell), dan macOS (`launchd`).
- **Whitelist Aman:** Mencegah _false positive_ pada situs berita, mesin pencari, dan platform developer.

## Struktur Proyek

```text
FJ-Desktop/
├── assets/logo.svg           # Logo vektor FJ-Desktop
├── internal/
│   ├── store/                # Penyimpanan blacklist & whitelist (thread-safe)
│   ├── api/                  # Local HTTP API untuk komunikasi dengan browser sensor
│   └── dns/                  # Local DNS Sinkhole (UDP/TCP) & upstream forwarder
├── sensor/
│   └── userscript.js         # Userscript Tampermonkey / Violentmonkey
├── packaging/
│   ├── linux-deb/            # systemd unit, build-deb.sh, panduan systemd-resolved
│   ├── linux-arch/           # PKGBUILD & pacman hook
│   ├── windows/              # Script PowerShell DNS & Scheduled Task
│   └── macos/                # launchd plist & helper networksetup
├── data/blacklist.json       # Database domain terblokir lokal
├── main.go
└── SPEC.md
```

## Cara Menjalankan (Development)

Pastikan **Go 1.22+** sudah terpasang:

```bash
git clone https://github.com/YoriSyahputra/FJ-Desktop.git
cd FJ-Desktop
go mod tidy

# Jalankan di port non-root untuk testing awal
go run . -dns-addr 127.0.0.1:5353 -api-addr 127.0.0.1:8787 -data data/blacklist.json
```

Tes pemblokiran DNS lewat terminal:

```bash
# Cek status API
curl -s http://127.0.0.1:8787/api/health

# Tambahkan domain uji coba ke blacklist
curl -s -X POST http://127.0.0.1:8787/api/block \
  -H "Content-Type: application/json" \
  -d '{"domain":"contoh-slot.site","reason":"test"}'

# Uji DNS sinkhole (harus mengembalikan 0.0.0.0)
dig @127.0.0.1 -p 5353 contoh-slot.site A +short
```

## Instalasi Permanen

- **Debian / Ubuntu (`.deb`):** Unduh paket `.deb` dari halaman **Releases** atau bangun lokal dengan `./packaging/linux-deb/build-deb.sh 0.1.0 amd64`, lalu ikuti panduan di `packaging/linux-deb/SYSTEMD-RESOLVED.md`.
- **Arch Linux:** Gunakan `makepkg -si` di folder `packaging/linux-arch/`.
- **Windows:** Jalankan `packaging/windows/install-dns.ps1` sebagai Administrator.
- **macOS:** Gunakan `packaging/macos/dns-setup.sh enable`.
- **Browser Sensor:** Pasang `sensor/userscript.js` ke ekstensi **Tampermonkey** atau **Violentmonkey** di browser Anda.

## Ekosistem Terkait

- **FJ-Mobile** _(Coming Soon)_ — Versi native untuk Android (`VpnService` + `AccessibilityService`) dan iOS.

## Lisensi

Dirilis di bawah lisensi [MIT](LICENSE).
