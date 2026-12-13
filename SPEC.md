# SPEC.md — FJ-Desktop v0.2.0 (Zero-Extension DNS Blocker + Native GUI)

## Tujuan

Aplikasi anti-judi online (judol) multi-OS (Linux, Windows, macOS) yang ramah orang awam: bekerja di seluruh browser tanpa ekstensi (tanpa Tampermonkey), tanpa Chromium/Electron, dengan aplikasi desktop GUI native untuk pemantauan real-time, notifikasi OS, dan manajemen blacklist/whitelist.

## Coding Rules for AI

- Kerjakan HANYA fase yang diminta pada prompt saat ini.
- Sebelum menulis kode, jelaskan singkat alur data antar-file yang akan dibuat atau diubah.
- Jangan gunakan Electron, WebView, atau browser headless berbasis Chromium. Gunakan Fyne v2 (`fyne.io/fyne/v2`) untuk GUI native.
- Beri komentar singkat berbahasa Indonesia hanya pada bagian logika penting.
- Setiap akhir fase, jalankan `go test -race ./...`, lalu commit dan push ke GitHub sesuai instruksi prompt.

## Struktur Folder (v0.2.0)

FJ-Desktop/
├── SPEC.md
├── README.md
├── assets/
│ ├── logo.svg
│ └── icon.png # Ikon PNG (dibuat dari logo.svg) untuk Fyne Window & System Tray
├── go.mod
├── main.go # Entry point daemon `fj-desktop`
├── cmd/
│ └── fj-gui/
│ └── main.go # Entry point aplikasi GUI native `fj-gui` (Fyne v2)
├── internal/
│ ├── store/ # Blacklist, whitelist, stats, dan event broadcaster (SSE)
│ ├── blocklist/ # Auto-sync blocklist judol publik (HaGeZi Gambling) + cache lokal
│ ├── inspector/ # Headless HTTP HTML/Meta/Alt/Script-bundle scanner + keywords.go
│ ├── api/ # Local HTTP API + `GET /api/events` (SSE) + `GET /api/stats` + whitelist API
│ └── dns/ # DNS Sinkhole + Canary Anti-DoH + trigger async inspector
├── sensor/ # (Opsional / Legacy) userscript.js untuk power user
├── packaging/ # Installer .deb, Arch PKGBUILD, Windows, macOS (menyertakan fj-desktop + fj-gui)
└── .github/workflows/
└── release.yml # Native matrix build (ubuntu-latest, windows-latest, macos-latest)

## Arsitektur Teknis Tambahan v0.2.0

1. **Blocklist Komunitas (`internal/blocklist`)**:
   - Unduh daftar domain judol publik (format hosts/domains, misal HaGeZi Gambling list) ke cache lokal (`community_blacklist.txt`) dan refresh berkala tiap 24 jam di background.
   - Jika offline, tetap pakai cache lokal tanpa mengganggu startup daemon.

2. **Zero-Extension Inspector (`internal/inspector`)**:
   - Menyimpan daftar lengkap `DomainKeywords`, `AssetKeywords`, `CoreKeywords`, dan `PageKeywords` di `keywords.go`.
   - Saat DNS menerima domain baru (tidak di whitelist, tidak di blacklist, belum di-cache aman dalam 24 jam), DNS membalas dengan TTL pendek (5 detik) dan mengirim domain ke worker pool async `inspector` (maksimal 4 worker paralel).
   - Worker melakukan HTTP GET (timeout 3 detik, max body 256 KB, custom User-Agent browser normal), mengekstrak `<title>`, `<meta>`, `img/amp-img alt`, `<script src>`, dan teks HTML.
   - Skoring: `DomainKeywords` (+2), `AssetKeywords` (+2), `CoreKeywords` (+1), `PageKeywords` (+1). Jika skor >= 3 -> otomatis `store.AddDomain()` + kirim event blokir ke GUI.

3. **Canary Anti-DoH & Event Stream (`internal/dns` & `internal/api`)**:
   - Query `use-application-dns.net` selalu dibalas `NXDOMAIN` agar Firefox otomatis memakai DNS sistem.
   - `GET /api/events` (Server-Sent Events / SSE) mengirim JSON event real-time `{"time":"...","domain":"...","source":"dns|inspector|blocklist","reason":"..."}` ke `fj-gui`.
   - Tambahan endpoint: `GET /api/stats`, `GET /api/whitelist`, `POST /api/whitelist`, `DELETE /api/whitelist?domain=...`.

4. **Native GUI (`cmd/fj-gui`)**:
   - Dibangun dengan `fyne.io/fyne/v2` + `desktop.App` (System Tray).
   - Terhubung ke daemon lokal `http://127.0.0.1:8787` (HTTP + SSE).
   - 4 Tab utama:
     a. **Dashboard:** Status daemon (Online/Offline), total domain diblokir, total blokir sesi ini, dan tombol quick-block domain manual.
     b. **Live Monitor:** Log real-time domain yang diblokir lengkap dengan jam dan alasan deteksi.
     c. **Blacklist:** Pencarian, tambah manual, dan hapus domain dari blacklist.
     d. **Whitelist:** Pencarian, tambah, dan hapus domain pengecualian.
   - Menampilkan notifikasi OS native (`app.SendNotification`) tiap kali event blokir baru masuk dari SSE.

## Tahapan Pengerjaan v0.2.0

- **Fase 6:** Implementasi `internal/inspector` (dengan keyword lengkap), `internal/blocklist`, update `internal/store`, `internal/dns`, dan `internal/api` (SSE + stats + whitelist) + unit test + commit & push.
- **Fase 7:** Konversi `assets/logo.svg` ke `assets/icon.png` dan implementasi aplikasi GUI native `cmd/fj-gui` (Fyne v2 + System Tray + Notifikasi) + commit & push.
- **Fase 8:** Update seluruh packaging multi-OS (`.deb`, Arch, Windows, macOS) agar menyertakan `fj-gui` + launcher `.desktop`, update `.github/workflows/release.yml` ke native build matrix, update `README.md`, commit, push, dan rilis tag `v0.2.0`.
