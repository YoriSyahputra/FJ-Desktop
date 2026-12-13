#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/../.." && pwd)"

RAW_VERSION="${1:-0.1.0}"
VERSION="${RAW_VERSION#v}"
ARCH="${2:-amd64}"
OUT_DIR="${OUT_DIR:-${ROOT_DIR}/dist}"
BIN_PATH="${BIN_PATH:-}"

case "${ARCH}" in
  amd64|arm64) ;;
  *)
    echo "Arsitektur tidak didukung: ${ARCH} (gunakan amd64 atau arm64)" >&2
    exit 1
    ;;
esac

STAGE_DIR="$(mktemp -d)"
trap 'rm -rf "${STAGE_DIR}"' EXIT

chmod 0755 "${STAGE_DIR}"
mkdir -m 0755 -p \
  "${STAGE_DIR}/DEBIAN" \
  "${STAGE_DIR}/usr" \
  "${STAGE_DIR}/usr/bin" \
  "${STAGE_DIR}/lib" \
  "${STAGE_DIR}/lib/systemd" \
  "${STAGE_DIR}/lib/systemd/system" \
  "${STAGE_DIR}/usr/share" \
  "${STAGE_DIR}/usr/share/fj-desktop" \
  "${STAGE_DIR}/usr/share/doc" \
  "${STAGE_DIR}/usr/share/doc/fj-desktop" \
  "${OUT_DIR}"

# Gunakan binary yang sudah di-compile jika BIN_PATH tersedia, atau compile langsung.
if [[ -n "${BIN_PATH}" && -f "${BIN_PATH}" ]]; then
  cp "${BIN_PATH}" "${STAGE_DIR}/usr/bin/fj-desktop"
else
  CGO_ENABLED=0 GOOS=linux GOARCH="${ARCH}" \
    go build -trimpath -ldflags="-s -w" -o "${STAGE_DIR}/usr/bin/fj-desktop" "${ROOT_DIR}"
fi
chmod 0755 "${STAGE_DIR}/usr/bin/fj-desktop"

install -m 0644 "${SCRIPT_DIR}/fj-desktop.service" \
  "${STAGE_DIR}/lib/systemd/system/fj-desktop.service"
install -m 0644 "${ROOT_DIR}/sensor/userscript.js" \
  "${STAGE_DIR}/usr/share/fj-desktop/userscript.js"
install -m 0644 "${SCRIPT_DIR}/SYSTEMD-RESOLVED.md" \
  "${STAGE_DIR}/usr/share/doc/fj-desktop/SYSTEMD-RESOLVED.md"

cat > "${STAGE_DIR}/DEBIAN/control" <<EOF
Package: fj-desktop
Version: ${VERSION}
Section: net
Priority: optional
Architecture: ${ARCH}
Depends: adduser, libcap2-bin
Maintainer: Yori Syahputra <https://github.com/YoriSyahputra/FJ-Desktop>
Description: Multi-OS anti-gambling (judol) DNS sinkhole daemon
 FJ-Desktop menggabungkan Local DNS Sinkhole dan sensor browser real-time
 untuk memblokir situs judi online secara permanen di seluruh sistem.
EOF

cat > "${STAGE_DIR}/DEBIAN/postinst" <<'EOF'
#!/usr/bin/env bash
set -e

if ! id -u fj-desktop >/dev/null 2>&1; then
  adduser --system --group --no-create-home --home /var/lib/fj-desktop fj-desktop
fi

mkdir -p /var/lib/fj-desktop
# Jangan timpa blacklist.json saat upgrade agar daftar blokir pengguna tetap utuh.
if [ ! -f /var/lib/fj-desktop/blacklist.json ]; then
  printf '[]\n' > /var/lib/fj-desktop/blacklist.json
fi
chown -R fj-desktop:fj-desktop /var/lib/fj-desktop

# Beri capability agar binary non-root dapat bind port 53 dengan aman.
if command -v setcap >/dev/null 2>&1; then
  setcap 'cap_net_bind_service=+ep' /usr/bin/fj-desktop || true
fi

if [ -d /run/systemd/system ]; then
  systemctl daemon-reload || true
fi

echo "FJ-Desktop terpasang. Baca /usr/share/doc/fj-desktop/SYSTEMD-RESOLVED.md"
echo "lalu jalankan: sudo systemctl enable --now fj-desktop.service"
EOF
chmod 0755 "${STAGE_DIR}/DEBIAN/postinst"

cat > "${STAGE_DIR}/DEBIAN/prerm" <<'EOF'
#!/usr/bin/env bash
set -e

if [ "$1" = "remove" ] && [ -d /run/systemd/system ]; then
  systemctl stop fj-desktop.service || true
  systemctl disable fj-desktop.service || true
fi
EOF
chmod 0755 "${STAGE_DIR}/DEBIAN/prerm"

DEB_PATH="${OUT_DIR}/fj-desktop_${VERSION}_${ARCH}.deb"
dpkg-deb --build --root-owner-group "${STAGE_DIR}" "${DEB_PATH}"
echo "Paket .deb berhasil dibuat: ${DEB_PATH}"
