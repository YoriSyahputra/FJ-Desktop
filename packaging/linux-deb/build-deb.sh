#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/../.." && pwd)"

RAW_VERSION="${1:-0.2.0}"
VERSION="${RAW_VERSION#v}"
ARCH="${2:-amd64}"
OUT_DIR="${OUT_DIR:-${ROOT_DIR}/dist}"
BIN_PATH="${BIN_PATH:-}"
GUI_BIN_PATH="${GUI_BIN_PATH:-}"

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
  "${STAGE_DIR}/etc" \
  "${STAGE_DIR}/etc/xdg" \
  "${STAGE_DIR}/etc/xdg/autostart" \
  "${STAGE_DIR}/usr" \
  "${STAGE_DIR}/usr/bin" \
  "${STAGE_DIR}/lib" \
  "${STAGE_DIR}/lib/systemd" \
  "${STAGE_DIR}/lib/systemd/system" \
  "${STAGE_DIR}/usr/share" \
  "${STAGE_DIR}/usr/share/applications" \
  "${STAGE_DIR}/usr/share/icons" \
  "${STAGE_DIR}/usr/share/icons/hicolor" \
  "${STAGE_DIR}/usr/share/icons/hicolor/256x256" \
  "${STAGE_DIR}/usr/share/icons/hicolor/256x256/apps" \
  "${STAGE_DIR}/usr/share/fj-desktop" \
  "${STAGE_DIR}/usr/share/doc" \
  "${STAGE_DIR}/usr/share/doc/fj-desktop" \
  "${OUT_DIR}"

# Paksa baseline ISA x86-64-v1 pada amd64 agar binary kompatibel di CPU non-AVX2.
AMD64_BUILD_ENV=()
if [[ "${ARCH}" == "amd64" ]]; then
  AMD64_BUILD_ENV=(
    GOAMD64=v1
    CGO_CFLAGS="-march=x86-64 -mtune=generic"
    CGO_CXXFLAGS="-march=x86-64 -mtune=generic"
  )
fi

# Siapkan binary daemon (fj-desktop).
if [[ -n "${BIN_PATH}" && -f "${BIN_PATH}" ]]; then
  cp "${BIN_PATH}" "${STAGE_DIR}/usr/bin/fj-desktop"
else
  env "${AMD64_BUILD_ENV[@]}" CGO_ENABLED=0 GOOS=linux GOARCH="${ARCH}" \
    go build -trimpath -ldflags="-s -w" -o "${STAGE_DIR}/usr/bin/fj-desktop" "${ROOT_DIR}"
fi
chmod 0755 "${STAGE_DIR}/usr/bin/fj-desktop"

# Siapkan binary GUI native Fyne (fj-gui) yang memerlukan CGO + X11/Wayland/OpenGL.
if [[ -n "${GUI_BIN_PATH}" && -f "${GUI_BIN_PATH}" ]]; then
  cp "${GUI_BIN_PATH}" "${STAGE_DIR}/usr/bin/fj-gui"
else
  (cd "${ROOT_DIR}" && env "${AMD64_BUILD_ENV[@]}" CGO_ENABLED=1 GOOS=linux GOARCH="${ARCH}" \
    go build -trimpath -ldflags="-s -w" -o "${STAGE_DIR}/usr/bin/fj-gui" ./cmd/fj-gui)
fi
chmod 0755 "${STAGE_DIR}/usr/bin/fj-gui"

install -m 0644 "${SCRIPT_DIR}/fj-desktop.service" \
  "${STAGE_DIR}/lib/systemd/system/fj-desktop.service"
install -m 0644 "${ROOT_DIR}/assets/icon.png" \
  "${STAGE_DIR}/usr/share/icons/hicolor/256x256/apps/fj-desktop.png"
install -m 0644 "${SCRIPT_DIR}/fj-desktop.desktop" \
  "${STAGE_DIR}/usr/share/applications/fj-desktop.desktop"
install -m 0644 "${SCRIPT_DIR}/fj-gui.desktop" \
  "${STAGE_DIR}/etc/xdg/autostart/fj-gui.desktop"
install -m 0644 "${ROOT_DIR}/sensor/userscript.js" \
  "${STAGE_DIR}/usr/share/fj-desktop/userscript.js"
install -m 0644 "${SCRIPT_DIR}/SYSTEMD-RESOLVED.md" \
  "${STAGE_DIR}/usr/share/doc/fj-desktop/SYSTEMD-RESOLVED.md"

cat > "${STAGE_DIR}/DEBIAN/conffiles" <<'EOF'
/etc/xdg/autostart/fj-gui.desktop
EOF

cat > "${STAGE_DIR}/DEBIAN/control" <<EOF
Package: fj-desktop
Version: ${VERSION}
Section: net
Priority: optional
Architecture: ${ARCH}
Depends: adduser, libcap2-bin, libgl1, libx11-6, libxcursor1, libxrandr2, libxinerama1, libxi6, libxxf86vm1, libwayland-client0, libwayland-cursor0, libwayland-egl1, libxkbcommon0
Maintainer: Yori Syahputra <https://github.com/YoriSyahputra/FJ-Desktop>
Description: Multi-OS anti-gambling (judol) DNS sinkhole daemon & native GUI
 FJ-Desktop menggabungkan Local DNS Sinkhole 3 lapis tanpa ekstensi dan
 aplikasi desktop GUI native untuk pemantauan dan manajemen blokir real-time.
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

if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications || true
fi

echo "FJ-Desktop & FJ-GUI terpasang. Baca /usr/share/doc/fj-desktop/SYSTEMD-RESOLVED.md"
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
