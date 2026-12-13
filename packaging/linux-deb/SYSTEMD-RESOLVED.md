# Panduan Mengarahkan `systemd-resolved` ke FJ-Desktop (Linux)

Pada banyak distro Linux modern (Ubuntu, Debian, Arch dengan systemd), `systemd-resolved` mengikat port `127.0.0.53:53` sebagai DNS stub listener. Agar seluruh query DNS sistem melewati Local DNS Sinkhole FJ-Desktop (`127.0.0.1:53`), lakukan langkah berikut:

## 1. Nonaktifkan Stub Listener & Arahkan DNS ke `127.0.0.1`

Buat direktori drop-in konfigurasi dan file `/etc/systemd/resolved.conf.d/fj-desktop.conf`:

```bash
sudo mkdir -p /etc/systemd/resolved.conf.d
sudo tee /etc/systemd/resolved.conf.d/fj-desktop.conf >/dev/null <<'EOF'
[Resolve]
DNS=127.0.0.1
FallbackDNS=1.1.1.1 8.8.8.8
DNSStubListener=no
EOF
```

## 2. Arahkan `/etc/resolv.conf` ke `resolv.conf` Non-Stub

```bash
sudo ln -sf /run/systemd/resolve/resolv.conf /etc/resolv.conf
```

## 3. Restart `systemd-resolved` & Aktifkan Layanan FJ-Desktop

```bash
sudo systemctl restart systemd-resolved
sudo systemctl enable --now fj-desktop.service
```

## 4. Verifikasi

```bash
resolvectl status
dig google.com +short
curl -s http://127.0.0.1:8787/api/health
```

## 5. Mengembalikan ke Pengaturan Awal (Rollback)

```bash
sudo systemctl disable --now fj-desktop.service
sudo rm -f /etc/systemd/resolved.conf.d/fj-desktop.conf
sudo ln -sf /run/systemd/resolve/stub-resolv.conf /etc/resolv.conf
sudo systemctl restart systemd-resolved
```
