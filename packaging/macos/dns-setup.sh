#!/usr/bin/env bash
set -euo pipefail

PLIST_PATH="/Library/LaunchDaemons/com.fjdesktop.daemon.plist"
DATA_DIR="/Library/Application Support/FJ-Desktop"

usage() {
  echo "Penggunaan: $0 {enable|disable|status}" >&2
  exit 1
}

require_root() {
  if [[ "${EUID}" -ne 0 ]]; then
    echo "Perintah ini memerlukan hak root (jalankan dengan sudo)." >&2
    exit 1
  fi
}

list_active_services() {
  # Lewati baris header pertama dan layanan yang dinonaktifkan (diawali tanda '*').
  networksetup -listallnetworkservices | tail -n +2 | grep -v '^\*' || true
}

flush_dns_cache() {
  dscacheutil -flushcache
  killall -HUP mDNSResponder 2>/dev/null || true
}

manage_gui_agent() {
  local action="$1"
  local target_user="${SUDO_USER:-$(stat -f '%Su' /dev/console 2>/dev/null || echo '')}"
  [[ -z "${target_user}" || "${target_user}" == "root" ]] && return 0

  local uid
  uid="$(id -u "${target_user}" 2>/dev/null || echo '')"
  local agent_plist
  agent_plist="$(eval echo "~${target_user}")/Library/LaunchAgents/com.fjdesktop.gui.plist"
  [[ -z "${uid}" || ! -f "${agent_plist}" ]] && return 0

  if [[ "${action}" == "enable" ]]; then
    launchctl bootstrap "gui/${uid}" "${agent_plist}" 2>/dev/null || true
  else
    launchctl bootout "gui/${uid}" "${agent_plist}" 2>/dev/null || true
  fi
}

cmd="${1:-}"
case "${cmd}" in
  enable)
    require_root
    mkdir -p "${DATA_DIR}"
    if [[ ! -f "${DATA_DIR}/blacklist.json" ]]; then
      printf '[]\n' > "${DATA_DIR}/blacklist.json"
    fi

    if [[ -f "${PLIST_PATH}" ]]; then
      launchctl load -w "${PLIST_PATH}" 2>/dev/null || true
    fi

    while IFS= read -r svc; do
      [[ -z "${svc}" ]] && continue
      networksetup -setdnsservers "${svc}" 127.0.0.1
      echo "DNS '${svc}' diarahkan ke 127.0.0.1"
    done < <(list_active_services)

    flush_dns_cache
    manage_gui_agent enable
    echo "FJ-Desktop DNS & GUI monitor aktif di macOS."
    ;;

  disable)
    require_root
    while IFS= read -r svc; do
      [[ -z "${svc}" ]] && continue
      networksetup -setdnsservers "${svc}" Empty
      echo "DNS '${svc}' dikembalikan ke DHCP (Empty)"
    done < <(list_active_services)

    manage_gui_agent disable
    if [[ -f "${PLIST_PATH}" ]]; then
      launchctl unload -w "${PLIST_PATH}" 2>/dev/null || true
    fi

    flush_dns_cache
    echo "DNS macOS dikembalikan ke pengaturan awal."
    ;;

  status)
    while IFS= read -r svc; do
      [[ -z "${svc}" ]] && continue
      echo "=== ${svc} ==="
      networksetup -getdnsservers "${svc}"
    done < <(list_active_services)
    ;;

  *)
    usage
    ;;
esac
