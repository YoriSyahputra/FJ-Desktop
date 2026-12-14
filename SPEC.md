# SPEC.md — FJ-Desktop v0.3.0 (Zero-Extension 4-Layer DNS Blocker + Modern Native GUI)

## Tujuan

Aplikasi anti-judi online (judol) multi-OS (Linux, Windows, macOS) yang ramah orang awam: bekerja di seluruh browser tanpa ekstensi (tanpa Tampermonkey), tanpa Chromium/Electron, dengan aplikasi desktop GUI native untuk pemantauan real-time, analitik kalender, notifikasi kustom, dan manajemen blacklist/whitelist.

## Coding Rules for AI

- Kerjakan HANYA fase yang diminta pada prompt saat ini.
- Sebelum menulis kode, jelaskan singkat alur data antar-file yang akan dibuat atau diubah.
- Jangan gunakan Electron, WebView, atau browser headless berbasis Chromium. Gunakan Fyne v2 (`fyne.io/fyne/v2`) untuk GUI native.
- Beri komentar singkat berbahasa Indonesia hanya pada bagian logika penting.
- Setiap akhir fase, jalankan `go test -race ./...`, lalu commit dan push ke GitHub sesuai instruksi prompt.

## Struktur Folder (v0.3.0)

```text
FJ-Desktop/
├── SPEC.md
├── README.md
├── assets/
│   ├── logo.svg
│   ├── icon.png                  # Ikon PNG untuk Fyne Window, System Tray, dan Toast
│   └── embed.go
├── go.mod
├── main.go                       # Entry point daemon fj-desktop
├── cmd/
│   └── fj-gui/
│       ├── main.go               # Orkestrasi Left Sidebar, halaman, SSE loop, & preferensi
│       ├── client.go             # Klien HTTP REST + /api/analytics + SSE auto-reconnect
│       ├── theme.go              # Custom fyne.Theme (Dark Mode default & Light Mode)
│       ├── ui_components.go      # ElevatedCard, KPICard, StatusPill, SourceBadge, Sidebar
│       ├── chart.go              # Custom vector AnalyticsChart (Line/Bar/Area/Candlestick)
│       └── toast.go              # Custom Toast Notification Manager (debounce + antrean)
├── internal/
│   ├── store/                    # Blacklist, default/custom whitelist diperluas, log, SSE, hook
│   ├── analytics/                # Persistent analytics.json (per jam + q1..q4, OHLC kalender)
│   ├── blocklist/                # Auto-sync blocklist judol publik (HaGeZi Gambling) + cache
│   ├── inspector/                # Hardened HTTP Inspector (gzip, WAF/CF unverified, keywords)
│   ├── api/                      # Local HTTP API + /api/events (SSE) + /api/analytics + whitelist
│   └── dns/                      # DNS Sinkhole + Anti-DoH + judol-infra + correlation.go
├── sensor/                       # (Opsional / Legacy) userscript.js untuk power user
├── packaging/                    # Installer .deb, Arch PKGBUILD, Windows, macOS
└── .github/workflows/
    └── release.yml               # Native matrix build (ubuntu-latest, windows-latest, macos-latest)
```

## Arsitektur Teknis `v0.3.0`

### 1. Backend & Core Engine (`internal/` & `main.go`)

1. **Blocklist Komunitas & Whitelist Diperluas (`internal/blocklist`, `internal/store`)**:
   - Auto-sync daftar domain judol publik (HaGeZi Gambling) ke cache lokal (`community_blacklist.txt`) tiap 24 jam dengan fallback offline aman.
   - `defaultWhitelist` diperluas agar mencakup layanan sistem & platform umum (`pinterest.com`, `facebook.com`, `instagram.com`, `x.com`, `twitter.com`, `reddit.com`, `tiktok.com`, `whatsapp.com`, `telegram.org`, `t.me`, `discord.com`, `linkedin.com`, `microsoft.com`, `apple.com`, `mozilla.org`, `amazonaws.com`, `akamai.net`, `fastly.net`, `jsdelivr.net`).
   - `store.RecordBlock` menyediakan hook (`SetOnBlock`) untuk meneruskan event blokir ke `analytics.Store`.

2. **Hardening HTTP Inspector (`internal/inspector`)**:
   - Mengirim `Accept-Encoding: gzip` secara eksplisit dan melakukan dekompresi `gzip` agar Cloudflare/CDN tidak membalas `zstd`/`br` mentah.
   - Mendeteksi proteksi anti-bot/WAF (`cf-mitigated: challenge` atau status `403`/`503` dengan body `"Just a moment..."`, `cf-browser-verification`, atau `challenge-platform`).
   - Domain yang terkena challenge **tidak** disimpan ke `safeCache` 24 jam dan ditandai `unverified` (`IsUnverified`).
   - Pre-flight sinkron terbatas (1.2 detik) + penyelesaian background (3 detik), skoring `DomainKeywords` (+2), `AssetKeywords` (+2), `CoreKeywords` (+1), `PageKeywords` (+1), serta perlindungan situs resmi (`protectedOfficialSuffixes`).

3. **Blokir Infrastruktur Backend Judol (`judol-infra`)**:
   - `JudolInfraPrefixes` (`jp-api.`, `jackpot-api.`, `rtp-api.`, `slot-api.`, `togel-api.`, `casino-api.`, `bola-api.`, `maxwin-api.`, `gacor-api.`, `pragmatic-api.`, `pgsoft-api.`, `bo-api.`, `judol-api.`).
   - Query DNS non-whitelist yang cocok langsung di-sinkhole (`0.0.0.0` / `::` / `NXDOMAIN`) dan mengirim event SSE `source: "judol-infra"`.

4. **DNS Temporal Correlation Engine (`internal/dns/correlation.go`)**:
   - `correlationTracker` mencatat kandidat domain web non-whitelist (mengecualikan `cdn.`, `static.`, `fonts.`, `img.`, `assets.`, `*.arpa`, dll.) dalam jendela geser 5 detik dengan auto-prune.
   - Saat query `judol-infra` terblokir, engine memilih kandidat terbaik dalam 5 detik terakhir (prioritas `unverified`, lalu terbaru):
     - Domain di whitelist tidak pernah diblokir.
     - Domain resmi (`protectedOfficialSuffixes`) tidak diblokir permanen dan hanya mengirim event SSE `source: "compromised-official"`.
     - Domain kandidat lain otomatis ditambahkan ke `blacklist.json` (`store.AddDomain`) dengan alasan `"DNS correlation: memicu API judol (<infra-domain>)"` dan event SSE `source: "dns-correlation"`.

5. **Persistent Calendar Analytics Store & API (`internal/analytics`, `internal/api`)**:
   - Menyimpan agregasi per jam (`YYYY-MM-DD HH`, timezone lokal OS) berisi `total` dan 4 sub-interval 15 menit (`q1..q4`) di `analytics.json` (penulisan atomic + debounced flush).
   - Endpoint `GET /api/analytics?range=day|week|month|year&date=YYYY-MM-DD` menghasilkan bucket kalender asli (`day`: 24 jam, `week`: 7 hari, `month`: 28/29/30/31 hari sesuai kalender asli termasuk tahun kabisat via `time.Date(year, month+1, 0, ...)`, `year`: 12 bulan `Jan`–`Des`) beserta data **OHLC** (`open`, `high`, `low`, `close`) nyata dari sub-interval.

### 2. Modern Native GUI (`cmd/fj-gui`)

1. **Dark/Light `fjTheme` & Komponen Non-Flat (`theme.go`, `ui_components.go`)**:
   - Palet **Dark Mode (default)** (`#0F172A` canvas, `#1E293B` surface, `#EF4444` accent) dan **Light Mode** (`#F1F5F9` canvas, `#FFFFFF` surface, `#DC2626` accent).
   - `ElevatedCard` (`CornerRadius: 12`, border 1px, drop shadow halus, padding lega), 4 `KPICard` berwarna, `StatusPill` Online/Offline, `SourceBadge` warna per sumber, dan **Left Sidebar Navigation** (Dashboard, Live Monitor, Blacklist, Whitelist, Settings).

2. **Custom Interactive Calendar Chart (`chart.go`)**:
   - `AnalyticsChart` (`widget.BaseWidget` berbasis `fyne.io/fyne/v2/canvas`) dengan pemilih periode (**Hari**, **Minggu**, **Bulan**, **Tahun**), navigasi `<`, `>`, `Hari Ini`, dan 4 gaya visualisasi (**Line**, **Bar**, **Area**, **Candlestick** OHLC).
   - Auto-refresh saat event SSE masuk dan saat rentang/tanggal berubah.

3. **Custom Toast Notification System (`toast.go`)**:
   - Custom Styled Toast dengan garis aksen warna, ikon FJ, domain + badge sumber, tombol tutup (`x`), auto-dismiss 4 detik, debounce 10 detik per domain, dan antrean maksimal 3 toast aktif.
   - 4 mode persisten via `app.Preferences()`: `Custom Popup + In-App (Default)`, `In-App Toast Only`, `OS Native`, dan `Nonaktif`.
