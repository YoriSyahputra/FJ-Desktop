#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/../.." && pwd)"

GUI_BIN="${1:-}"
OUT_APP="${2:-${ROOT_DIR}/dist/FJ-Desktop.app}"

if [[ -z "${GUI_BIN}" || ! -f "${GUI_BIN}" ]]; then
  echo "Penggunaan: $0 <path-ke-binary-fj-gui> [path-output-FJ-Desktop.app]" >&2
  exit 1
fi

rm -rf "${OUT_APP}"
mkdir -p "${OUT_APP}/Contents/MacOS" "${OUT_APP}/Contents/Resources"

install -m 0755 "${GUI_BIN}" "${OUT_APP}/Contents/MacOS/fj-gui"
install -m 0644 "${ROOT_DIR}/assets/icon.png" "${OUT_APP}/Contents/Resources/icon.png"

cat > "${OUT_APP}/Contents/Info.plist" <<'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key>
  <string>FJ-Desktop</string>
  <key>CFBundleDisplayName</key>
  <string>FJ-Desktop</string>
  <key>CFBundleIdentifier</key>
  <string>com.yorisyahputra.fjdesktop</string>
  <key>CFBundleVersion</key>
  <string>0.2.0</string>
  <key>CFBundleShortVersionString</key>
  <string>0.2.0</string>
  <key>CFBundleExecutable</key>
  <string>fj-gui</string>
  <key>CFBundleIconFile</key>
  <string>icon.png</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
EOF

echo "App bundle macOS berhasil dibuat: ${OUT_APP}"
