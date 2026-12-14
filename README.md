<div align="center">
  <img src="assets/logo.svg" alt="FJ-Desktop Logo" width="180" />
  <h1>FJ-Desktop (Fuck Judol) v0.3.0</h1>
  <p><strong>Blokir situs judi online (judol) secara permanen di semua browser tanpa ekstensi, dilengkapi Dashboard Analitik Kalender &amp; GUI desktop native.</strong></p>

  <p>
    <img src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go&logoColor=white" alt="Go" />
    <img src="https://img.shields.io/badge/GUI-Fyne%20v2-0284C7?style=flat" alt="Fyne v2" />
    <img src="https://img.shields.io/badge/Platform-Linux%20%7C%20Windows%20%7C%20macOS-lightgrey?style=flat" alt="Platform" />
    <img src="https://img.shields.io/badge/License-MIT-green?style=flat" alt="License" />
  </p>
</div>

---

## Tentang FJ-Desktop v0.3.0

**FJ-Desktop** adalah **Zero-Extension DNS Blocker + Native GUI**: pengguna awam tidak perlu memasang ekstensi browser atau Tampermonkey. Cukup pasang satu paket sesuai OS, seluruh browser dan aplikasi di perangkat terlindungi oleh **4 lapis pertahanan otomatis**, dilengkapi aplikasi desktop modern `fj-gui` (grafik kalender interaktif, tema Dark/Light, Live Monitor ber-badge warna, dan Custom Toast Notification).

### Arsitektur Pertahanan 4 Lapis Zero-Extension (v0.3.0)

```text
[Semua Browser & Aplikasi di OS]
       │
       ├── 1. Lapis 1 — Blocklist Komunitas & Lokal
       │      ├── Daftar blokir lokal (data/blacklist.json) + Whitelist platform aman diperluas
       │      └── Auto-sync HaGeZi Gambling Blocklist tiap 24 jam (cache offline aman)
       │
       ├── 2. Lapis 2 — DNS Sinkhole + Anti-DoH + Judol-Infra Blocker (:53)
       │      ├── use-application-dns.net ──► NXDOMAIN (Firefox patuh ke DNS lokal)
       │      ├── Prefiks API judol (jp-api.*, rtp-api.*, slot-api.*, dll.) ──► Sinkhole langsung
       │      └── Domain baru web         ──► Pre-flight HTTP Inspector (maks 1.2s / TTL 0 fallback)
       │
       ├── 3. Lapis 3 — Hardened Headless HTTP Inspector (gzip + anti-cloaking, tanpa Chromium)
       │      ├── Kirim Accept-Encoding: gzip + dekompresi gzip otomatis
       │      ├── Deteksi challenge Cloudflare/WAF ("Just a moment...", cf-mitigated) ──► unverified
       │      └── Skoring HTML/Meta/AMP/SPA ──► Skor >= 3 ──► Auto-Block + Event SSE
       │
       └── 4. Lapis 4 — DNS Temporal Correlation Engine (Jendela 5 Detik)
              ├── Mengaitkan panggilan API judol-infra dengan domain web pemicu dalam 5 detik terakhir
              ├── Memprioritaskan domain unverified (di balik Cloudflare) dan melewati whitelist
              └── Situs resmi (.go.id/.ac.id) hanya memicu peringatan; lainnya auto-block + SSE
                                                   │
                                                   ▼
                  [Persistent Calendar Analytics (/api/analytics) + FJ-GUI Native v0.3.0]
```

## Fitur Utama

- **Zero-Extension di Semua Browser:** Melindungi Chrome, Firefox, Edge, Brave, Safari, hingga aplikasi desktop tanpa perlu memasang ekstensi.
- **Tahan Cloudflare Challenge & Kompresi `gzip`:** Inspector kini memaksa `Accept-Encoding: gzip` serta menandai situs yang tertahan WAF/Cloudflare sebagai `unverified` (tidak pernah lolos ke safe-cache 24 jam).
- **Deteksi Infrastruktur Backend & Korelasi DNS 5 Detik:** Memblokir panggilan API jackpot jaringan judol (`jp-api.`, `slot-api.`, `rtp-api.`, dll.) dan otomatis menelusuri situs korban injeksi di balik Cloudflare yang memicunya.
- **Dashboard & Grafik Kalender Interaktif (`fj-gui`):**
  - Desain desktop modern non-flat dengan **Left Sidebar Navigation**, **Dark Mode (default) & Light Mode**, 4 kartu KPI berwarna, serta **Status Pill** Online/Offline.
  - Grafik vektor kalender asli (`Hari` 24 jam, `Minggu` 7 hari, `Bulan` 28/29/30/31 hari akurat termasuk tahun kabisat, `Tahun` 12 bulan) dengan **4 gaya chart**: *Line*, *Bar*, *Area*, dan *Candlestick (OHLC)*.
  - **Custom Toast Notification:** Toast bergaya kartu modern dengan debounce 10 detik per domain, antrean maks 3 toast, auto-dismiss 4 detik, serta 4 mode notifikasi persisten di menu **Settings**.

---

## Cara Instalasi (Untuk Pengguna Umum)

Unduh rilis terbaru dari halaman [**GitHub Releases**](https://github.com/YoriSyahputra/FJ-Desktop/releases):

### 1. Debian / Ubuntu / Linux Mint (`.deb`)
Satu paket `.deb` sudah berisi daemon `fj-desktop`, aplikasi GUI `fj-gui`, ikon menu aplikasi, dan autostart tray:
```bash
sudo apt install ./fj-desktop_0.3.0_amd64.deb
```
Lalu arahkan `systemd-resolved` ke DNS lokal sesuai panduan `/usr/share/doc/fj-desktop/SYSTEMD-RESOLVED.md` dan aktifkan daemon:
```bash
sudo systemctl enable --now fj-desktop.service
```
Buka **FJ-Desktop** dari menu aplikasi desktop (atau akan muncul otomatis di System Tray saat login berikutnya).

> **Catatan XFCE / Linux Desktop:** Jika ikon System Tray FJ-Desktop tidak terlihat di panel XFCE, pastikan plugin **Status Tray Plugin** (atau *Status Notifier Plugin*) sudah ditambahkan ke Panel XFCE (*Panel Preferences -> Items -> Add -> Status Tray Plugin*).

### 2. Arch Linux (`PKGBUILD`)
```bash
cd packaging/linux-arch
makepkg -si
sudo systemctl enable --now fj-desktop.service
```
*(Ikuti panduan `/usr/share/doc/fj-desktop/SYSTEMD-RESOLVED.md` jika memakai `systemd-resolved`.)*

### 3. Windows 10 / 11 (`.zip`)
1. Ekstrak `fj-desktop_0.3.0_windows_amd64.zip`.
2. Klik kanan PowerShell -> **Run as Administrator**, masuk ke folder ekstrak, lalu jalankan:
   ```powershell
   .\install-dns.ps1
   ```
   Script ini otomatis mendaftarkan daemon `fj-desktop.exe` di latar belakang, memasang shortcut `fj-gui.exe` di Start Menu & Startup, dan mengarahkan DNS adapter aktif ke `127.0.0.1`.
3. Untuk menghapus dan mengembalikan DNS ke normal (DHCP):
   ```powershell
   .\uninstall-dns.ps1
   ```

### 4. macOS Apple Silicon & Intel (`.tar.gz`)
1. Ekstrak `fj-desktop_0.3.0_macos_arm64.tar.gz` (atau `amd64` untuk Mac Intel).
2. Jalankan installer satu langkah di Terminal:
   ```bash
   sudo ./install-macos.sh
   ```
   Daemon akan terpasang sebagai `LaunchDaemon`, aplikasi **FJ-Desktop.app** terpasang di `/Applications`, dan DNS jaringan otomatis diarahkan ke `127.0.0.1`.
3. Untuk menonaktifkan dan mengembalikan DNS ke DHCP:
   ```bash
   sudo ./dns-setup.sh disable
   ```

---

## Struktur Proyek (v0.3.0)

```text
FJ-Desktop/
├── assets/
│   ├── logo.svg              # Logo vektor FJ-Desktop
│   ├── icon.png              # Ikon 256x256 PNG untuk window, tray, & toast GUI
│   └── embed.go              # //go:embed icon.png
├── cmd/
│   └── fj-gui/               # Aplikasi GUI native Fyne v2 (sidebar, chart, theme, toast)
├── internal/
│   ├── store/                # Blacklist, whitelist diperluas, ring buffer log, SSE hook
│   ├── analytics/            # Persistent analytics.json (per jam + q1..q4, OHLC kalender)
│   ├── blocklist/            # Auto-sync HaGeZi Gambling list + cache lokal 24 jam
│   ├── inspector/            # Hardened HTTP HTML/AMP/SPA/gzip inspector + keywords.go
│   ├── api/                  # Local HTTP API (127.0.0.1:8787) + /api/analytics + /api/events
│   └── dns/                  # Local DNS Sinkhole + judol-infra + temporal correlation.go
├── sensor/                   # (Opsional / Legacy) userscript.js untuk power user
├── packaging/                # Paket .deb, Arch PKGBUILD, Windows PowerShell, macOS app
├── data/blacklist.json       # Database domain terblokir lokal
├── main.go                   # Entry point daemon fj-desktop
└── SPEC.md                   # Spesifikasi teknis v0.3.0
```

## Cara Menjalankan dari Source (Development)

Pastikan **Go 1.26+** (serta header `libgl1-mesa-dev xorg-dev libwayland-dev libxkbcommon-dev` di Linux untuk Fyne) sudah terpasang:

```bash
git clone https://github.com/YoriSyahputra/FJ-Desktop.git
cd FJ-Desktop
go mod tidy

# Terminal 1: Jalankan daemon DNS Sinkhole (port non-root 5353 untuk dev)
go run . -dns-addr 127.0.0.1:5353 -api-addr 127.0.0.1:8787 -data data/blacklist.json

# Terminal 2: Jalankan aplikasi GUI native
go run ./cmd/fj-gui -api-addr http://127.0.0.1:8787
```

Jalankan seluruh unit test:
```bash
go test -race ./...
```

## Ekosistem Terkait

- **FJ-Mobile** _(Coming Soon)_ — Versi native untuk Android (`VpnService` + `AccessibilityService`) dan iOS.

## Lisensi

Dirilis di bawah lisensi [MIT](LICENSE).
