// ==UserScript==
// @name         FJ-Desktop Browser Sensor (Anti-Judol)
// @namespace    https://github.com/YoriSyahputra/FJ-Desktop
// @version      2.1.0
// @description  Sensor heuristik real-time untuk mendeteksi situs judi online dan melaporkannya ke daemon DNS Sinkhole FJ-Desktop.
// @match        *://*/*
// @run-at       document-start
// @grant        GM_getValue
// @grant        GM_setValue
// @grant        GM_xmlhttpRequest
// @connect      127.0.0.1
// ==/UserScript==

(function () {
  'use strict';

  const API_BLOCK_URL = 'http://127.0.0.1:8787/api/block';
  const STORAGE_KEY = 'fj_blocked_domains_v1';
  const SCORE_THRESHOLD = 3;

  const SAFE_DOMAINS = [
    'localhost',
    '127.0.0.1',
    'google.com',
    'googleapis.com',
    'gstatic.com',
    'youtube.com',
    'youtu.be',
    'github.com',
    'githubusercontent.com',
    'cloudflare.com',
    'wikipedia.org',
  ];

  // Kata kunci nama domain (+2 poin)
  const DOMAIN_KEYWORDS = [
    'slot', 'gacor', 'maxwin', 'togel', 'toto', 'judi', 'judol',
    'casino', 'poker', 'sbobet', 'bet88', 'slot88', 'hokislot',
    'koislot', 'raja88', 'bola88', 'pragmatic', 'pgsoft', 'mahjongways',
    'spaceman', 'olympus', 'bandar', 'taruhan', 'idnplay', 'rtp',
  ];

  // Kata kunci inti judi online (+1 poin per kecocokan unik)
  const CORE_KEYWORDS = [
    'slot gacor', 'judi online', 'situs slot', 'link alternatif',
    'daftar slot', 'login slot', 'rtp live', 'rtp slot', 'bocoran rtp',
    'togel online', 'bandar togel', 'live casino', 'sbobet',
    'pragmatic play', 'pg soft', 'gates of olympus', 'mahjong ways',
    'starlight princess', 'spaceman', 'maxwin', 'pola gacor', 'jam gacor',
    'scatter hitam', 'deposit pulsa', 'deposit dana', 'depo tanpa potongan',
    'withdraw cepat', 'bonus new member', 'garansi kekalahan',
    'prediksi togel', 'keluaran hk', 'keluaran sgp', 'keluaran sdy',
    'toto macau', 'idn poker', 'bandar bola', 'mix parlay',
  ];

  // Kata kunci pendukung halaman (+1 poin per kecocokan unik)
  const PAGE_KEYWORDS = [
    'jackpot', 'free spin', 'freespin', 'buy spin', 'turnover',
    'rollingan', 'cashback', 'minimal deposit', 'minimal wd',
    'slot88', 'gacor hari ini', 'anti rungkad', 'rungkad', 'jp paus',
    'sensational', 'perkalian', 'x500', 'x1000', 'live chat 24 jam',
    'klaim bonus', 'depo 10rb', 'slot dana', 'slot qris',
  ];

  const host = normalizeHost(window.location.hostname);
  if (!host || isSafeDomain(host)) {
    return;
  }

  let isLocked = false;
  let daemonNotified = false;
  let scanTimer = null;
  let scanObserver = null;
  let fallbackInterval = null;
  let overlayHost = null;
  let overlayGuardObserver = null;
  let overlayGuardInterval = null;
  let statusBadgeEl = null;

  function normalizeHost(rawHost) {
    return String(rawHost || '')
      .trim()
      .toLowerCase()
      .replace(/\.+$/, '')
      .replace(/^www\./, '');
  }

  function isSafeDomain(domain) {
    if (/^\d+\.\d+\.\d+\.\d+$/.test(domain) || domain.includes(':')) {
      return domain === '127.0.0.1' || domain === '::1';
    }
    return SAFE_DOMAINS.some(
      (safe) => domain === safe || domain.endsWith('.' + safe)
    );
  }

  function getBlockedCache() {
    try {
      const val = GM_getValue(STORAGE_KEY, {});
      return val && typeof val === 'object' ? val : {};
    } catch (_) {
      return {};
    }
  }

  function saveToLocalCache(domain, reason) {
    try {
      const cache = getBlockedCache();
      cache[domain] = { reason, blockedAt: Date.now() };
      GM_setValue(STORAGE_KEY, cache);
    } catch (_) {
      // Abaikan jika storage Tampermonkey gagal agar pemblokiran UI tetap berjalan.
    }
  }

  // Kirim laporan ke daemon Go via GM_xmlhttpRequest agar bebas dari blokir Mixed Content (HTTPS -> HTTP) dan CORS.
  function reportToDaemon(domain, reason) {
    if (daemonNotified) {
      return;
    }
    daemonNotified = true;

    if (typeof GM_xmlhttpRequest !== 'function') {
      updateDaemonStatus('Mode Lokal Browser (GM_xmlhttpRequest tidak tersedia)');
      return;
    }

    try {
      GM_xmlhttpRequest({
        method: 'POST',
        url: API_BLOCK_URL,
        headers: { 'Content-Type': 'application/json' },
        data: JSON.stringify({ domain, reason }),
        timeout: 2500,
        onload: function (res) {
          if (res.status >= 200 && res.status < 300) {
            updateDaemonStatus('Sinkhole Aktif: domain dilaporkan ke daemon FJ-Desktop');
          } else {
            updateDaemonStatus('Mode Lokal Browser (API merespons HTTP ' + res.status + ')');
          }
        },
        onerror: function () {
          updateDaemonStatus('Mode Lokal Browser (daemon FJ-Desktop sedang offline)');
        },
        ontimeout: function () {
          updateDaemonStatus('Mode Lokal Browser (daemon FJ-Desktop timeout)');
        },
      });
    } catch (_) {
      updateDaemonStatus('Mode Lokal Browser (daemon FJ-Desktop tidak terjangkau)');
    }
  }

  function updateDaemonStatus(text) {
    if (statusBadgeEl) {
      statusBadgeEl.textContent = text;
    }
  }

  // Hitung skor heuristik berdasarkan nama domain, title, meta description, teks halaman, dan alt gambar.
  function evaluatePage() {
    let score = 0;
    const reasons = [];

    // Buang segmen TLD terakhir agar tidak salah deteksi pada TLD umum.
    const hostParts = host.split('.');
    const hostBody = hostParts.length > 1 ? hostParts.slice(0, -1).join('.') : host;

    const matchedDomainKws = [];
    for (const kw of DOMAIN_KEYWORDS) {
      if (hostBody.includes(kw)) {
        matchedDomainKws.push(kw);
      }
    }
    if (matchedDomainKws.length > 0) {
      score += 2;
      reasons.push('domain:' + matchedDomainKws.slice(0, 3).join(', '));
    }

    const metaParts = [];
    if (document.title) {
      metaParts.push(document.title);
    }

    const metaNodes = document.querySelectorAll(
      'meta[name="description"], meta[property="og:description"], meta[name="keywords"]'
    );
    metaNodes.forEach((el) => {
      const content = el.getAttribute('content');
      if (content) {
        metaParts.push(content);
      }
    });

    const imgNodes = document.querySelectorAll('img[alt], amp-img[alt]');
    imgNodes.forEach((el) => {
      const alt = el.getAttribute('alt');
      if (alt) {
        metaParts.push(alt);
      }
    });

    const bodyText = document.body && document.body.innerText
      ? document.body.innerText.slice(0, 50000)
      : '';

    const combinedText = (metaParts.join(' ') + ' ' + bodyText).toLowerCase();

    const matchedCore = [];
    for (const kw of CORE_KEYWORDS) {
      if (combinedText.includes(kw)) {
        matchedCore.push(kw);
      }
    }
    if (matchedCore.length > 0) {
      score += matchedCore.length;
      reasons.push('core:' + matchedCore.slice(0, 4).join(', '));
    }

    const matchedPage = [];
    for (const kw of PAGE_KEYWORDS) {
      if (combinedText.includes(kw)) {
        matchedPage.push(kw);
      }
    }
    if (matchedPage.length > 0) {
      score += matchedPage.length;
      reasons.push('page:' + matchedPage.slice(0, 4).join(', '));
    }

    return {
      score,
      reason: reasons.join(' | ') || 'heuristic-match',
    };
  }

  function stopMediaAndLoading() {
    try {
      window.stop();
    } catch (_) {
      // Abaikan jika browser menolak window.stop() pada fase tertentu.
    }
    try {
      document.querySelectorAll('video, audio').forEach((media) => {
        media.pause();
        media.muted = true;
      });
    } catch (_) {
      // Abaikan error akses elemen media.
    }
  }

  function createOverlayElement(reason) {
    const container = document.createElement('div');
    container.id = 'fj-desktop-lock-overlay';
    container.setAttribute(
      'style',
      'position:fixed!important;inset:0!important;width:100vw!important;height:100vh!important;' +
        'z-index:2147483647!important;display:block!important;visibility:visible!important;' +
        'opacity:1!important;pointer-events:auto!important;margin:0!important;padding:0!important;'
    );

    const shadow = container.attachShadow({ mode: 'closed' });
    const wrapper = document.createElement('div');
    wrapper.setAttribute(
      'style',
      'box-sizing:border-box;width:100%;height:100%;background:radial-gradient(circle at top,#1f2937,#0b1120);' +
        'color:#f8fafc;font-family:system-ui,-apple-system,Segoe UI,Roboto,sans-serif;' +
        'display:flex;align-items:center;justify-content:center;padding:24px;'
    );

    const card = document.createElement('div');
    card.setAttribute(
      'style',
      'max-width:540px;width:100%;background:rgba(15,23,42,0.92);border:1px solid #ef4444;' +
        'border-radius:16px;padding:28px;box-shadow:0 24px 60px rgba(0,0,0,0.65);text-align:center;'
    );

    const title = document.createElement('h1');
    title.textContent = 'Akses Situs Diblokir oleh FJ-Desktop';
    title.setAttribute('style', 'margin:0 0 12px;font-size:22px;font-weight:700;color:#fca5a5;');

    const desc = document.createElement('p');
    desc.textContent = 'Domain "' + host + '" terdeteksi mengandung konten perjudian online (judol) dan telah dikunci.';
    desc.setAttribute('style', 'margin:0 0 14px;font-size:15px;line-height:1.5;color:#cbd5e1;');

    const reasonBox = document.createElement('div');
    reasonBox.textContent = 'Alasan: ' + reason;
    reasonBox.setAttribute(
      'style',
      'background:#1e293b;border-radius:8px;padding:10px 12px;font-size:12px;' +
        'color:#94a3b8;word-break:break-word;margin-bottom:14px;'
    );

    statusBadgeEl = document.createElement('div');
    statusBadgeEl.textContent = 'Menghubungkan ke daemon FJ-Desktop...';
    statusBadgeEl.setAttribute(
      'style',
      'font-size:12px;color:#38bdf8;background:rgba(56,189,248,0.12);' +
        'border-radius:999px;padding:6px 12px;display:inline-block;'
    );

    card.appendChild(title);
    card.appendChild(desc);
    card.appendChild(reasonBox);
    card.appendChild(statusBadgeEl);
    wrapper.appendChild(card);
    shadow.appendChild(wrapper);

    return container;
  }

  function ensureOverlayMounted(reason) {
    const root = document.documentElement;
    if (!root) {
      return;
    }

    root.style.setProperty('overflow', 'hidden', 'important');
    if (document.body) {
      document.body.style.setProperty('overflow', 'hidden', 'important');
    }

    if (!overlayHost || !root.contains(overlayHost)) {
      overlayHost = createOverlayElement(reason);
      root.appendChild(overlayHost);
    }
  }

  // Kunci halaman dengan overlay anti-tamper yang otomatis terpasang ulang jika dihapus JS situs.
  function lockPage(reason) {
    if (isLocked) {
      return;
    }
    isLocked = true;

    if (scanObserver) {
      scanObserver.disconnect();
      scanObserver = null;
    }
    if (fallbackInterval) {
      clearInterval(fallbackInterval);
      fallbackInterval = null;
    }
    if (scanTimer) {
      clearTimeout(scanTimer);
      scanTimer = null;
    }

    stopMediaAndLoading();
    ensureOverlayMounted(reason);

    if (!overlayGuardObserver && document.documentElement) {
      overlayGuardObserver = new MutationObserver(() => {
        ensureOverlayMounted(reason);
      });
      overlayGuardObserver.observe(document.documentElement, {
        childList: true,
        subtree: false,
      });
    }

    if (!overlayGuardInterval) {
      overlayGuardInterval = setInterval(() => {
        ensureOverlayMounted(reason);
      }, 800);
    }
  }

  function triggerBlock(reason) {
    saveToLocalCache(host, reason);
    lockPage(reason);
    reportToDaemon(host, reason);
  }

  function runScan() {
    if (isLocked || !document.documentElement) {
      return;
    }
    const result = evaluatePage();
    if (result.score >= SCORE_THRESHOLD) {
      triggerBlock(result.reason + ' (skor:' + result.score + ')');
    }
  }

  function scheduleScan() {
    if (isLocked || scanTimer) {
      return;
    }
    scanTimer = setTimeout(() => {
      scanTimer = null;
      runScan();
    }, 250);
  }

  // Jika domain sudah masuk cache lokal, langsung kunci halaman sejak document-start.
  const cached = getBlockedCache();
  if (cached[host]) {
    const cachedReason = cached[host].reason || 'cached-local-blacklist';
    if (document.documentElement) {
      lockPage(cachedReason);
    } else {
      document.addEventListener('DOMContentLoaded', () => lockPage(cachedReason), { once: true });
    }
    reportToDaemon(host, cachedReason);
    return;
  }

  function initScanner() {
    if (isLocked) {
      return;
    }

    runScan();

    if (document.documentElement && !scanObserver) {
      scanObserver = new MutationObserver(() => {
        scheduleScan();
      });
      scanObserver.observe(document.documentElement, {
        childList: true,
        subtree: true,
        attributes: true,
        attributeFilter: ['alt', 'content'],
      });
    }

    // Fallback interval untuk SPA lambat dan hidrasi komponen AMP.
    let ticks = 0;
    fallbackInterval = setInterval(() => {
      ticks += 1;
      runScan();
      if (isLocked || ticks >= 20) {
        clearInterval(fallbackInterval);
        fallbackInterval = null;
      }
    }, 1500);
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', initScanner, { once: true });
  } else {
    initScanner();
  }
})();
