export function createReleaseManager({ lang }) {
  const REPO_SLUG = 'jarvisluk/pebble-remote-desktop';
  const FALLBACK_VERSION = '1.1.10';
  const TESTFLIGHT_URL = 'https://testflight.apple.com/join/j6FUgSM9';
  const RELEASES_PAGE_URL = `https://github.com/${REPO_SLUG}/releases`;
  const LATEST_RELEASE_URL = `https://github.com/${REPO_SLUG}/releases/latest`;
  const RELEASE_CACHE_KEY = 'pebble-rd-site-latest-release';
  const RELEASE_CACHE_TTL_MS = 15 * 60 * 1000;

  let detectedPlatform = { os: 'unknown', arch: 'arm64', cardKey: null };
  let latestRelease = {
    version: FALLBACK_VERSION,
    tag: `v${FALLBACK_VERSION}`,
    assets: [],
  };

  async function detectDevicePlatform() {
    const ua = navigator.userAgent || '';
    const navPlatform = (navigator.platform || '').toLowerCase();
    let os = 'unknown';
    let arch = 'amd64';

    if (/android/i.test(ua)) {
      os = 'android';
      arch = 'arm64';
    } else if (
      /iphone|ipad|ipod/i.test(ua) ||
      (navPlatform === 'macintel' && navigator.maxTouchPoints > 1)
    ) {
      os = 'ios';
      arch = 'arm64';
    } else if (/mac os x|macintosh/i.test(ua) || navPlatform.includes('mac')) {
      os = 'macos';
      arch = 'arm64';
    } else if (/windows|win32|win64/i.test(ua) || navPlatform.includes('win')) {
      os = 'windows';
      arch = /arm64|aarch64/i.test(ua) ? 'arm64' : 'amd64';
    } else if (/linux/i.test(ua) || navPlatform.includes('linux')) {
      os = 'linux';
      arch = /arm64|aarch64/i.test(ua) ? 'arm64' : 'amd64';
    }

    if (navigator.userAgentData && typeof navigator.userAgentData.getHighEntropyValues === 'function') {
      try {
        const hints = await navigator.userAgentData.getHighEntropyValues(['platform', 'architecture']);
        const p = (hints.platform || '').toLowerCase();
        const a = (hints.architecture || '').toLowerCase();
        if (p.includes('mac')) os = 'macos';
        else if (p.includes('android')) os = 'android';
        else if (p.includes('win')) os = 'windows';
        else if (p.includes('linux')) os = 'linux';
        if (a === 'arm' || a === 'arm64') arch = 'arm64';
        else if (a === 'x86' || a === 'x86_64' || a === 'amd64') arch = 'amd64';
      } catch {
        // Keep UA fallback
      }
    }

    const cardKey =
      os === 'macos'
        ? 'macos'
        : os === 'ios'
          ? 'ios'
          : os === 'android'
            ? 'android'
            : os === 'windows' || os === 'linux'
              ? 'desktop-web'
              : null;

    detectedPlatform = { os, arch, cardKey };
  }

  function findAssetUrl(patterns) {
    for (const re of patterns) {
      const hit = latestRelease.assets.find((a) => re.test(a.name));
      if (hit && hit.browser_download_url) {
        return { url: hit.browser_download_url, filename: hit.name };
      }
    }
    return { url: LATEST_RELEASE_URL, filename: '' };
  }

  function resolvePlatformDownload(os, arch) {
    if (os === 'macos') {
      const hit = findAssetUrl([
        /^PebbleRemoteDesktop_.*_macos_arm64\.app\.zip$/i,
        /^PebbleRemoteDesktop_.*_macos_.*\.dmg$/i,
        /darwin_arm64/i,
      ]);
      return {
        ...hit,
        label: {
          en: 'Download for macOS (Apple Silicon)',
          zh: '下载 macOS 版（Apple Silicon）',
        },
        ext: '.app.zip · Apple Silicon',
      };
    }
    if (os === 'android') {
      const hit = findAssetUrl([/\.apk$/i]);
      return {
        ...hit,
        label: {
          en: 'Download for Android (.apk)',
          zh: '下载 Android 版（.apk）',
        },
        ext: '.apk · Material 3',
      };
    }
    if (os === 'windows') {
      const a = arch === 'arm64' ? 'arm64' : 'amd64';
      const hit = findAssetUrl([
        new RegExp(`windows_${a}.*\\.zip$`, 'i'),
        /windows_amd64.*\.zip$/i,
      ]);
      const archLabel = a === 'arm64' ? 'ARM64' : 'x64';
      return {
        ...hit,
        label: {
          en: `Download for Windows (${archLabel})`,
          zh: `下载 Windows 版（${archLabel}）`,
        },
        ext: `.zip · Windows ${archLabel}`,
      };
    }
    if (os === 'linux') {
      const a = arch === 'arm64' ? 'arm64' : 'amd64';
      const hit = findAssetUrl([
        new RegExp(`linux_${a}.*\\.tar\\.gz$`, 'i'),
        /linux_amd64.*\.tar\\.gz$/i,
      ]);
      const archLabel = a === 'arm64' ? 'ARM64' : 'x64';
      return {
        ...hit,
        label: {
          en: `Download for Linux (${archLabel})`,
          zh: `下载 Linux 版（${archLabel}）`,
        },
        ext: `.tar.gz · Linux ${archLabel}`,
      };
    }
    if (os === 'ios') {
      return {
        url: TESTFLIGHT_URL,
        filename: '',
        external: true,
        label: {
          en: 'Get iOS & iPadOS on TestFlight',
          zh: '通过 TestFlight 安装 iOS / iPadOS',
        },
        ext: 'TestFlight · iOS & iPadOS',
      };
    }
    return {
      url: RELEASES_PAGE_URL,
      filename: '',
      label: {
        en: 'Download Latest Release',
        zh: '下载最新 Release',
      },
      ext: latestRelease.tag,
    };
  }

  function applyExternalTarget(el, isExternal) {
    if (!el) return;
    if (isExternal) {
      el.setAttribute('target', '_blank');
      el.setAttribute('rel', 'noopener noreferrer');
    } else {
      el.removeAttribute('target');
      el.removeAttribute('rel');
    }
  }

  function renderDownloadTargets() {
    const dl = resolvePlatformDownload(detectedPlatform.os, detectedPlatform.arch);
    const isIOS = detectedPlatform.os === 'ios';
    const heroBtn = document.getElementById('hero-download-btn');
    const heroMeta = document.getElementById('hero-download-meta');
    const navBtn = document.getElementById('nav-download-btn');
    const mobileNavBtn = document.getElementById('mobile-nav-download-btn');

    if (heroBtn) {
      heroBtn.textContent = dl.label[lang] || dl.label.en;
      heroBtn.href = dl.url;
      applyExternalTarget(heroBtn, Boolean(dl.external));
      if (dl.filename) {
        heroBtn.setAttribute('download', dl.filename);
      } else {
        heroBtn.removeAttribute('download');
      }
    }

    if (navBtn) {
      if (isIOS) {
        navBtn.textContent = lang === 'zh' ? 'TestFlight 安装' : 'TestFlight';
        navBtn.href = TESTFLIGHT_URL;
        applyExternalTarget(navBtn, true);
      } else {
        navBtn.textContent = lang === 'zh' ? '版本发布' : 'Releases';
        navBtn.href = RELEASES_PAGE_URL;
        applyExternalTarget(navBtn, true);
      }
    }

    if (mobileNavBtn) {
      if (isIOS) {
        mobileNavBtn.textContent = lang === 'zh' ? 'iOS TestFlight 安装 ↗' : 'iOS TestFlight ↗';
        mobileNavBtn.href = TESTFLIGHT_URL;
        applyExternalTarget(mobileNavBtn, true);
      } else {
        mobileNavBtn.textContent = lang === 'zh' ? '版本发布' : 'Releases';
        mobileNavBtn.href = RELEASES_PAGE_URL;
        applyExternalTarget(mobileNavBtn, true);
      }
    }

    if (heroMeta) {
      const otherText = lang === 'zh' ? '全部平台与版本' : 'All platforms & releases';
      const parts = [`<span>${latestRelease.tag}</span>`];
      if (dl.filename) {
        parts.push(`<span>·</span><code>${dl.filename}</code>`);
      } else if (dl.ext) {
        parts.push(`<span>·</span><span>${dl.ext}</span>`);
      }
      if (!isIOS) {
        const tfLabel = lang === 'zh' ? 'iOS TestFlight ↗' : 'iOS TestFlight ↗';
        parts.push(`<span>·</span><a href="${TESTFLIGHT_URL}" target="_blank" rel="noopener noreferrer">${tfLabel}</a>`);
      }
      parts.push(`<span>·</span><a href="#clients">${otherText} ↓</a>`);
      heroMeta.innerHTML = parts.join('');
    }

    document.querySelectorAll('[data-platform-card]').forEach((card) => {
      const isCurrent = card.getAttribute('data-platform-card') === detectedPlatform.cardKey;
      card.classList.toggle('is-current', isCurrent);
      const badge = card.querySelector('.platform-badge');
      if (badge) badge.hidden = !isCurrent;
    });

    const macDl = resolvePlatformDownload('macos', 'arm64');
    const iosDl = resolvePlatformDownload('ios', 'arm64');
    const androidDl = resolvePlatformDownload('android', 'arm64');
    const desktopOs = detectedPlatform.os === 'windows' ? 'windows' : 'linux';
    const desktopArch =
      detectedPlatform.os === 'windows' || detectedPlatform.os === 'linux'
        ? detectedPlatform.arch
        : 'amd64';
    const desktopDl = resolvePlatformDownload(desktopOs, desktopArch);

    const macLink = document.querySelector('[data-download-platform="macos"]');
    if (macLink) {
      macLink.href = macDl.url;
      if (macDl.filename) macLink.setAttribute('download', macDl.filename);
    }

    document.querySelectorAll('[data-download-platform="ios"]').forEach((iosLink) => {
      iosLink.href = iosDl.url;
      iosLink.removeAttribute('download');
      applyExternalTarget(iosLink, true);
    });

    const androidLink = document.querySelector('[data-download-platform="android"]');
    if (androidLink) {
      androidLink.href = androidDl.url;
      if (androidDl.filename) androidLink.setAttribute('download', androidDl.filename);
    }

    const desktopLink = document.querySelector('[data-download-platform="desktop"]');
    const desktopExt = document.getElementById('desktop-platform-ext');
    if (desktopLink) {
      desktopLink.href = desktopDl.url;
      if (desktopDl.filename) desktopLink.setAttribute('download', desktopDl.filename);
    }
    if (desktopExt) {
      desktopExt.textContent = desktopDl.ext;
    }
  }

  async function fetchLatestRelease() {
    try {
      const raw = sessionStorage.getItem(RELEASE_CACHE_KEY);
      if (raw) {
        const cached = JSON.parse(raw);
        if (
          cached &&
          typeof cached.ts === 'number' &&
          Date.now() - cached.ts < RELEASE_CACHE_TTL_MS &&
          cached.release &&
          cached.release.tag
        ) {
          latestRelease = cached.release;
          renderDownloadTargets();
          return;
        }
      }
    } catch {
      // Ignore storage errors
    }

    try {
      const opts = { headers: { Accept: 'application/vnd.github+json' } };
      if (typeof AbortSignal !== 'undefined' && typeof AbortSignal.timeout === 'function') {
        opts.signal = AbortSignal.timeout(4000);
      }
      const resp = await fetch(`https://api.github.com/repos/${REPO_SLUG}/releases/latest`, opts);
      if (!resp.ok) return;
      const data = await resp.json();
      if (data && data.tag_name) {
        latestRelease = {
          tag: data.tag_name,
          version: data.tag_name.replace(/^v/, ''),
          assets: Array.isArray(data.assets) ? data.assets : [],
        };
        try {
          sessionStorage.setItem(
            RELEASE_CACHE_KEY,
            JSON.stringify({ ts: Date.now(), release: latestRelease }),
          );
        } catch {
          // Ignore storage errors
        }
        renderDownloadTargets();
      }
    } catch {
      // Keep fallback version silently
    }
  }

  return { detectDevicePlatform, renderDownloadTargets, fetchLatestRelease, resolvePlatformDownload };
}
