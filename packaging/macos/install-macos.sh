#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

if [[ "${EUID}" -ne 0 ]]; then
  echo "Jalankan installer macOS ini dengan sudo: sudo $0" >&2
  exit 1
fi

TARGET_USER="${SUDO_USER:-$(stat -f '%Su' /dev/console 2>/dev/null || echo '')}"
DAEMON_BIN="${SCRIPT_DIR}/fj-desktop"
APP_BUNDLE="${SCRIPT_DIR}/FJ-Desktop.app"
GUI_BIN="${SCRIPT_DIR}/fj-gui"

if [[ ! -f "${DAEMON_BIN}" ]]; then
  echo "Binary fj-desktop tidak ditemukan di ${SCRIPT_DIR}" >&2
  exit 1
fi

install -d -m 0755 /usr/local/bin "/Library/Application Support/FJ-Desktop"
install -m 0755 "${DAEMON_BIN}" /usr/local/bin/fj-desktop
install -m 0644 "${SCRIPT_DIR}/com.fjdesktop.daemon.plist" /Library/LaunchDaemons/com.fjdesktop.daemon.plist

# Pasang FJ-Desktop.app ke /Applications dan daftarkan LaunchAgent user agar monitor aktif saat login.
if [[ -d "${APP_BUNDLE}" ]]; then
  rm -rf /Applications/FJ-Desktop.app
  cp -R "${APP_BUNDLE}" /Applications/FJ-Desktop.app
elif [[ -f "${GUI_BIN}" ]] && [[ -x "${SCRIPT_DIR}/build-app.sh" ]]; then
  "${SCRIPT_DIR}/build-app.sh" "${GUI_BIN}" /Applications/FJ-Desktop.app
fi

if [[ -n "${TARGET_USER}" && "${TARGET_USER}" != "root" && -f "${SCRIPT_DIR}/com.fjdesktop.gui.plist" ]]; then
  USER_HOME="$(eval echo "~${TARGET_USER}")"
  AGENT_DIR="${USER_HOME}/Library/LaunchAgents"
  mkdir -p "${AGENT_DIR}"
  install -m 0644 "${SCRIPT_DIR}/com.fjdesktop.gui.plist" "${AGENT_DIR}/com.fjdesktop.gui.plist"
  chown -R "${TARGET_USER}:staff" "${AGENT_DIR}/com.fjdesktop.gui.plist"
fi

chmod +x "${SCRIPT_DIR}/dns-setup.sh"
"${SCRIPT_DIR}/dns-setup.sh" enable

echo "Instalasi macOS selesai. Buka FJ-Desktop melalui /Applications/FJ-Desktop.app."
