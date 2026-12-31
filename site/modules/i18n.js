export const SITE_LOCALES = [
  { code: 'en', label: 'English' },
  { code: 'zh-CN', label: '简体中文' },
  { code: 'zh-TW', label: '繁體中文' },
  { code: 'ja', label: '日本語' },
  { code: 'ko', label: '한국어' },
  { code: 'ru', label: 'Русский' },
  { code: 'es', label: 'Español' },
  { code: 'fr', label: 'Français' },
  { code: 'de', label: 'Deutsch' },
];

export const SITE_LANG_KEY = 'pebble-site-lang';

export function normalizeSiteLocale(raw) {
  if (!raw) return null;
  const lower = String(raw).trim().replace(/_/g, '-').toLowerCase();
  if (!lower) return null;
  if (
    lower === 'zh-tw' ||
    lower === 'zh-hk' ||
    lower === 'zh-mo' ||
    lower.startsWith('zh-hant')
  ) {
    return 'zh-TW';
  }
  if (lower === 'zh' || lower.startsWith('zh')) return 'zh-CN';
  if (lower.startsWith('ja')) return 'ja';
  if (lower.startsWith('ko')) return 'ko';
  if (lower.startsWith('ru')) return 'ru';
  if (lower.startsWith('es')) return 'es';
  if (lower.startsWith('fr')) return 'fr';
  if (lower.startsWith('de')) return 'de';
  if (lower.startsWith('en')) return 'en';
  return null;
}

export function resolveActiveSiteLocale() {
  const isZhPage = /\/zh(\/|$)/i.test(window.location.pathname);
  if (isZhPage) return 'zh-CN';
  try {
    const qLang = new URLSearchParams(window.location.search).get('lang');
    const qNorm = normalizeSiteLocale(qLang);
    if (qNorm) return qNorm;
  } catch {
    // ignore
  }
  try {
    const saved = normalizeSiteLocale(localStorage.getItem(SITE_LANG_KEY));
    if (saved && saved !== 'zh-CN') return saved;
  } catch {
    // ignore
  }
  return 'en';
}

export const SITE_COPY = {
  en: {
    htmlLang: 'en',
    dark: 'Dark',
    light: 'Light',
    themeToLight: 'Switch to light mode',
    themeToDark: 'Switch to dark mode',
    copied: 'Copied',
    copy: 'Copy',
    hudCollapse: 'Hide HUD',
    hudExpand: 'Controls',
    trackpad: 'Trackpad',
    touch: 'Direct Touch',
    filled: 'Filled ✓',
    fillNow: 'Autofill',
    releases: 'Releases',
    allPlatforms: 'All platforms & releases',
    dlMac: 'Download for macOS (Apple Silicon)',
    dlAndroid: 'Download for Android (.apk)',
    dlWin: 'Download for Windows',
    dlLinux: 'Download for Linux',
    dlIOS: 'Download on the App Store',
    dlLatest: 'Download Latest Release',
    nav: ['Stage Preview', 'Capabilities', 'Security', 'Clients', 'FAQ'],
    heroEyebrow: 'Standalone 120Hz Remote Desktop · Source-Available · Post-Quantum Vault',
    heroTitle: 'Ultra-low-latency 120Hz remote desktop, built for zero trust.',
    heroSub: "Standalone 120Hz, source-available (free for personal & non-commercial use) remote desktop—distinct from Pebble Bot's built-in 4K60 agent view. Stream across macOS, iOS, Android, Windows, Linux, and Web over LAN direct or pure-Go multi-protocol mesh with Touch ID / Face ID and post-quantum Vault autofill. Created by Jarvis Luk · Sister app to Pebble (jarvisluk/Pebble-Bot) · Not affiliated with pebble.bot.",
    heroSecondaryCta: 'Explore Live Stage',
    transports: {
      studio: 'LAN Direct · QUIC',
      gpu: 'QUIC P2P Mesh',
      book: 'LAN mDNS Auto-Discovery',
    },
    steps: {
      handshake: 'Mutual TLS 1.3 + Ed25519 Handshake (34%)',
      decoding: 'WebCodecs Hardware Decoder Ready (78%)',
      ready: '120Hz Stream Locked · Zero-Clipboard Ready (100%)',
    },
  },
  'zh-CN': {
    htmlLang: 'zh-Hans',
    dark: '深色',
    light: '浅色',
    themeToLight: '切换为浅色模式',
    themeToDark: '切换为深色模式',
    copied: '已复制',
    copy: '复制',
    hudCollapse: '收起控制条',
    hudExpand: '控制条',
    trackpad: '触控板模式',
    touch: '直触模式',
    filled: '已注入 ✓',
    fillNow: '安全填充',
    releases: '版本发布',
    allPlatforms: '全部平台与版本',
    dlMac: '下载 macOS 版（Apple Silicon）',
    dlAndroid: '下载 Android 版（.apk）',
    dlWin: '下载 Windows 版',
    dlLinux: '下载 Linux 版',
    dlIOS: '前往 App Store 下载',
    dlLatest: '下载最新 Release',
    nav: ['实时舞台', '核心能力', '安全配对', '原生端下载', '常见问题'],
    heroEyebrow: '独立 120Hz 远程桌面 · 源码可见 · 后量子密码库',
    heroTitle: '超低延迟 120Hz 远程桌面，生而零信任。',
    heroSub: '独立 120Hz、源码可见（个人及非商业用途免费）远程桌面应用——区别于 Pebble Bot 内置 4K60 协同视图。通过局域网/USB 直连或内置纯 Go 多协议网格（QUIC/UDP、Tailcat、TCP/TLS 443、WSS、HTTP/2 与 L7 自动回落），在 macOS、iOS、Android、Windows、Linux 与 Web 间流畅串流硬件加速桌面。由 Jarvis Luk 打造 · Pebble（jarvisluk/Pebble-Bot）姐妹应用 · 与 pebble.bot 无关。',
    heroSecondaryCta: '体验实时舞台',
    transports: {
      studio: '局域网直连 · QUIC',
      gpu: 'P2P QUIC 网格',
      book: '局域网 mDNS 自动发现',
    },
    steps: {
      handshake: 'Ed25519 + 后量子 mTLS 1.3 握手（34%）',
      decoding: 'WebCodecs 硬件解码就绪（78%）',
      ready: '120Hz 画面已锁定 · 零剪贴板就绪（100%）',
    },
  },
  'zh-TW': {
    htmlLang: 'zh-Hant',
    dark: '深色',
    light: '淺色',
    themeToLight: '切換為淺色模式',
    themeToDark: '切換為深色模式',
    copied: '已複製',
    copy: '複製',
    hudCollapse: '收合控制列',
    hudExpand: '控制列',
    trackpad: '觸控板模式',
    touch: '直觸模式',
    filled: '已填入 ✓',
    fillNow: '自動填入',
    releases: '版本發布',
    allPlatforms: '全部平台與版本',
    dlMac: '下載 macOS 版（Apple Silicon）',
    dlAndroid: '下載 Android 版（.apk）',
    dlWin: '下載 Windows 版',
    dlLinux: '下載 Linux 版',
    dlIOS: '前往 App Store 下載',
    dlLatest: '下載最新版本',
    nav: ['即時舞台', '核心能力', '安全配對', '用戶端下載', '常見問題'],
    heroEyebrow: '120Hz 硬體視訊 · 區域網路與 QUIC Mesh · 後量子密碼庫',
    heroTitle: '為零信任打造的 120Hz 超低延遲遠端桌面。',
    heroSub: '透過區域網路直連或純 Go QUIC P2P Mesh 跨 macOS、iOS、Android 與 Web 串流硬體加速桌面，結合 Touch ID / Face ID 與零剪貼簿後量子密碼庫自動填入。',
    heroSecondaryCta: '體驗即時舞台',
    transports: {
      studio: '區域網路直連 · QUIC',
      gpu: 'QUIC P2P 網狀網路',
      book: '區域網路 mDNS 自動探索',
    },
    steps: {
      handshake: 'Ed25519 + 後量子 mTLS 1.3 交握（34%）',
      decoding: 'WebCodecs 硬體解碼就緒（78%）',
      ready: '120Hz 串流已鎖定 · 零剪貼簿就緒（100%）',
    },
  },
  ja: {
    htmlLang: 'ja',
    dark: 'ダーク',
    light: 'ライト',
    themeToLight: 'ライトモードに切替',
    themeToDark: 'ダークモードに切替',
    copied: 'コピー済み',
    copy: 'コピー',
    hudCollapse: 'HUDを隠す',
    hudExpand: 'コントロール',
    trackpad: 'トラックパッド',
    touch: '直接タッチ',
    filled: '入力完了 ✓',
    fillNow: '自動入力',
    releases: 'リリース',
    allPlatforms: 'すべてのプラットフォーム',
    dlMac: 'macOS 版をダウンロード (Apple Silicon)',
    dlAndroid: 'Android 版をダウンロード (.apk)',
    dlWin: 'Windows 版をダウンロード',
    dlLinux: 'Linux 版をダウンロード',
    dlIOS: 'App Store でダウンロード',
    dlLatest: '最新リリースをダウンロード',
    nav: ['ライブステージ', '機能', 'セキュリティ', 'クライアント', 'FAQ'],
    heroEyebrow: '120Hz ハードウェア映像 · LAN & QUIC Mesh · 耐量子保管庫',
    heroTitle: 'ゼロトラスト設計の超低遅延 120Hz リモートデスクトップ。',
    heroSub: 'LAN 直結または純 Go 製 QUIC P2P Mesh で macOS・iOS・Android・Web へハードウェア加速デスクトップを配信。Touch ID / Face ID とゼロクリップボード耐量子保管庫の自動入力に対応。',
    heroSecondaryCta: 'ライブステージを見る',
    transports: {
      studio: 'LAN 直結 · QUIC',
      gpu: 'QUIC P2P Mesh',
      book: 'LAN mDNS 自動検出',
    },
    steps: {
      handshake: 'Mutual TLS 1.3 + Ed25519 ハンドシェイク (34%)',
      decoding: 'WebCodecs ハードウェアデコーダ準備完了 (78%)',
      ready: '120Hz ストリーム安定 · ゼロクリップボード準備完了 (100%)',
    },
  },
  ko: {
    htmlLang: 'ko',
    dark: '다크',
    light: '라이트',
    themeToLight: '라이트 모드로 전환',
    themeToDark: '다크 모드로 전환',
    copied: '복사됨',
    copy: '복사',
    hudCollapse: 'HUD 숨기기',
    hudExpand: '컨트롤',
    trackpad: '트랙패드',
    touch: '직접 터치',
    filled: '입력 완료 ✓',
    fillNow: '자동 입력',
    releases: '릴리스',
    allPlatforms: '모든 플랫폼 및 릴리스',
    dlMac: 'macOS 다운로드 (Apple Silicon)',
    dlAndroid: 'Android 다운로드 (.apk)',
    dlWin: 'Windows 다운로드',
    dlLinux: 'Linux 다운로드',
    dlIOS: 'App Store에서 다운로드',
    dlLatest: '최신 릴리스 다운로드',
    nav: ['스테이지 미리보기', '주요 기능', '보안', '클라이언트', 'FAQ'],
    heroEyebrow: '120Hz 하드웨어 비디오 · LAN & QUIC Mesh · 양자 내성 금고',
    heroTitle: '제로 트러스트를 위한 초저지연 120Hz 원격 데스크톱.',
    heroSub: 'LAN 직접 연결 또는 순수 Go QUIC P2P Mesh로 macOS, iOS, Android, Web에서 하드웨어 가속 데스크톱을 스트리밍하고 Touch ID / Face ID 및 제로 클립보드 양자 내성 금고 자동 입력을 지원합니다.',
    heroSecondaryCta: '라이브 스테이지 보기',
    transports: {
      studio: 'LAN 직접 연결 · QUIC',
      gpu: 'QUIC P2P Mesh',
      book: 'LAN mDNS 자동 검색',
    },
    steps: {
      handshake: 'Mutual TLS 1.3 + Ed25519 핸드셰이크 (34%)',
      decoding: 'WebCodecs 하드웨어 디코더 준비 완료 (78%)',
      ready: '120Hz 스트림 잠금 · 제로 클립보드 준비 완료 (100%)',
    },
  },
  ru: {
    htmlLang: 'ru',
    dark: 'Тёмная',
    light: 'Светлая',
    themeToLight: 'Светлая тема',
    themeToDark: 'Тёмная тема',
    copied: 'Скопировано',
    copy: 'Копировать',
    hudCollapse: 'Скрыть HUD',
    hudExpand: 'Управление',
    trackpad: 'Трекпад',
    touch: 'Прямой ввод',
    filled: 'Введено ✓',
    fillNow: 'Автозаполнение',
    releases: 'Релизы',
    allPlatforms: 'Все платформы и релизы',
    dlMac: 'Скачать для macOS (Apple Silicon)',
    dlAndroid: 'Скачать для Android (.apk)',
    dlWin: 'Скачать для Windows',
    dlLinux: 'Скачать для Linux',
    dlIOS: 'Загрузить в App Store',
    dlLatest: 'Скачать последний релиз',
    nav: ['Демо', 'Возможности', 'Безопасность', 'Клиенты', 'FAQ'],
    heroEyebrow: '120 Гц аппаратное видео · LAN и QUIC Mesh · Постквантовый Сейф',
    heroTitle: 'Удалённый рабочий стол 120 Гц с минимальной задержкой и нулевым доверием.',
    heroSub: 'Аппаратно ускоренная передача экрана между macOS, iOS, Android и Web по LAN или P2P QUIC Mesh на чистом Go — с Touch ID / Face ID и постквантовым Сейфом без буфера обмена.',
    heroSecondaryCta: 'Открыть демо',
    transports: {
      studio: 'LAN напрямую · QUIC',
      gpu: 'QUIC P2P Mesh',
      book: 'Автопоиск LAN mDNS',
    },
    steps: {
      handshake: 'Рукопожатие mTLS 1.3 + Ed25519 (34%)',
      decoding: 'Аппаратный декодер WebCodecs готов (78%)',
      ready: 'Поток 120 Гц стабилен · Без буфера обмена (100%)',
    },
  },
  es: {
    htmlLang: 'es',
    dark: 'Oscuro',
    light: 'Claro',
    themeToLight: 'Cambiar a modo claro',
    themeToDark: 'Cambiar a modo oscuro',
    copied: 'Copiado',
    copy: 'Copiar',
    hudCollapse: 'Ocultar HUD',
    hudExpand: 'Controles',
    trackpad: 'Trackpad',
    touch: 'Tacto directo',
    filled: 'Rellenado ✓',
    fillNow: 'Autorrellenar',
    releases: 'Versiones',
    allPlatforms: 'Todas las plataformas',
    dlMac: 'Descargar para macOS (Apple Silicon)',
    dlAndroid: 'Descargar para Android (.apk)',
    dlWin: 'Descargar para Windows',
    dlLinux: 'Descargar para Linux',
    dlIOS: 'Descargar en App Store',
    dlLatest: 'Descargar última versión',
    nav: ['Vista previa', 'Funciones', 'Seguridad', 'Clientes', 'FAQ'],
    heroEyebrow: 'Vídeo 120Hz por hardware · LAN y QUIC Mesh · Bóveda poscuántica',
    heroTitle: 'Escritorio remoto 120Hz de latencia ultrabaja y confianza cero.',
    heroSub: 'Transmite escritorios acelerados por hardware en macOS, iOS, Android y Web mediante LAN directa o malla P2P QUIC en Go puro, con Touch ID / Face ID y Bóveda poscuántica sin portapapeles.',
    heroSecondaryCta: 'Explorar vista en vivo',
    transports: {
      studio: 'LAN directa · QUIC',
      gpu: 'Malla QUIC P2P',
      book: 'Descubrimiento LAN mDNS',
    },
    steps: {
      handshake: 'Handshake mTLS 1.3 + Ed25519 (34%)',
      decoding: 'Decodificador hardware WebCodecs listo (78%)',
      ready: 'Flujo 120Hz activo · Sin portapapeles listo (100%)',
    },
  },
  fr: {
    htmlLang: 'fr',
    dark: 'Sombre',
    light: 'Clair',
    themeToLight: 'Passer en mode clair',
    themeToDark: 'Passer en mode sombre',
    copied: 'Copié',
    copy: 'Copier',
    hudCollapse: 'Masquer HUD',
    hudExpand: 'Contrôles',
    trackpad: 'Trackpad',
    touch: 'Tactile direct',
    filled: 'Saisi ✓',
    fillNow: 'Remplir',
    releases: 'Versions',
    allPlatforms: 'Toutes les plateformes',
    dlMac: 'Télécharger pour macOS (Apple Silicon)',
    dlAndroid: 'Télécharger pour Android (.apk)',
    dlWin: 'Télécharger pour Windows',
    dlLinux: 'Télécharger pour Linux',
    dlIOS: 'Télécharger dans l’App Store',
    dlLatest: 'Télécharger la dernière version',
    nav: ['Aperçu', 'Capacités', 'Sécurité', 'Clients', 'FAQ'],
    heroEyebrow: 'Vidéo matérielle 120Hz · LAN & QUIC Mesh · Coffre post-quantique',
    heroTitle: 'Bureau à distance 120Hz à latence minimale, conçu pour le zéro confiance.',
    heroSub: 'Diffusez vos bureaux accélérés sur macOS, iOS, Android et Web en LAN direct ou Mesh P2P QUIC en Go pur, avec Touch ID / Face ID et remplissage post-quantique sans presse-papiers.',
    heroSecondaryCta: 'Explorer l’aperçu',
    transports: {
      studio: 'LAN direct · QUIC',
      gpu: 'Mesh QUIC P2P',
      book: 'Découverte LAN mDNS',
    },
    steps: {
      handshake: 'Poignée de main mTLS 1.3 + Ed25519 (34%)',
      decoding: 'Décodeur matériel WebCodecs prêt (78%)',
      ready: 'Flux 120Hz verrouillé · Sans presse-papiers prêt (100%)',
    },
  },
  de: {
    htmlLang: 'de',
    dark: 'Dunkel',
    light: 'Hell',
    themeToLight: 'Zum hellen Modus wechseln',
    themeToDark: 'Zum dunklen Modus wechseln',
    copied: 'Kopiert',
    copy: 'Kopieren',
    hudCollapse: 'HUD ausblenden',
    hudExpand: 'Steuerung',
    trackpad: 'Trackpad',
    touch: 'Direkt-Touch',
    filled: 'Ausgefüllt ✓',
    fillNow: 'Ausfüllen',
    releases: 'Releases',
    allPlatforms: 'Alle Plattformen & Releases',
    dlMac: 'Für macOS laden (Apple Silicon)',
    dlAndroid: 'Für Android laden (.apk)',
    dlWin: 'Für Windows laden',
    dlLinux: 'Für Linux laden',
    dlIOS: 'Im App Store laden',
    dlLatest: 'Neuestes Release laden',
    nav: ['Vorschau', 'Funktionen', 'Sicherheit', 'Clients', 'FAQ'],
    heroEyebrow: '120Hz Hardware-Video · LAN & QUIC Mesh · Post-Quanten-Tresor',
    heroTitle: 'Latenzarmer 120Hz-Remote-Desktop für Zero Trust.',
    heroSub: 'Streamen Sie hardwarebeschleunigte Desktops über macOS, iOS, Android und Web per LAN-Direktverbindung oder reinem Go-QUIC-P2P-Mesh — mit Touch ID / Face ID und Post-Quanten-Tresor ohne Zwischenablage.',
    heroSecondaryCta: 'Live-Vorschau starten',
    transports: {
      studio: 'LAN Direkt · QUIC',
      gpu: 'QUIC P2P Mesh',
      book: 'LAN mDNS-Erkennung',
    },
    steps: {
      handshake: 'mTLS 1.3 + Ed25519 Handshake (34%)',
      decoding: 'WebCodecs Hardware-Decoder bereit (78%)',
      ready: '120Hz-Stream aktiv · Ohne Zwischenablage bereit (100%)',
    },
  },
};

export function applySiteLocaleOverrides(locale) {
  const copy = SITE_COPY[locale] || SITE_COPY.en;
  document.documentElement.lang = copy.htmlLang || locale;
  if (locale === 'en' || locale === 'zh-CN') return copy;

  const navLinks = document.querySelectorAll('.nav-links > a:not(.nav-sibling-link)');
  navLinks.forEach((a, idx) => {
    if (copy.nav[idx]) a.textContent = copy.nav[idx];
  });
  const mobileNavLinks = document.querySelectorAll('.mobile-nav-links > a:not(#mobile-nav-download-btn):not([target="_blank"])');
  mobileNavLinks.forEach((a, idx) => {
    if (copy.nav[idx]) a.textContent = copy.nav[idx];
  });
  const eyebrowSpan = document.querySelector('.hero-eyebrow span:last-child');
  if (eyebrowSpan && copy.heroEyebrow) eyebrowSpan.textContent = copy.heroEyebrow;
  const h1 = document.querySelector('.hero h1');
  if (h1 && copy.heroTitle) h1.textContent = copy.heroTitle;
  const heroSub = document.querySelector('.hero-sub');
  if (heroSub && copy.heroSub) heroSub.textContent = copy.heroSub;
  const secondaryCta = document.querySelector('.hero-cta .btn-secondary');
  if (secondaryCta && copy.heroSecondaryCta) secondaryCta.textContent = copy.heroSecondaryCta;
  document.querySelectorAll('.copy-btn').forEach((btn) => {
    btn.textContent = copy.copy;
  });
  return copy;
}
