import { en } from '../lib/i18n/en';
import type { Locale, LocalePreference } from '../types/api';

export type MessageKey = string;

export const SUPPORTED_LOCALES: readonly Locale[] = [
  'en',
  'zh-CN',
  'zh-TW',
  'ja',
  'ko',
  'ru',
  'es',
  'fr',
  'de',
];

export const LOCALE_NATIVE_LABELS: Record<Locale, string> = {
  en: 'English',
  'zh-CN': '简体中文', // i18n:allow-cjk
  'zh-TW': '繁體中文', // i18n:allow-cjk
  ja: '日本語', // i18n:allow-cjk
  ko: '한국어', // i18n:allow-cjk
  ru: 'Русский',
  es: 'Español',
  fr: 'Français',
  de: 'Deutsch',
};

const loadedDictionaries: Partial<Record<Locale, Record<string, string>>> = {
  en,
};

const pendingLocaleLoads: Partial<Record<Locale, Promise<Record<string, string>>>> = {};

/**
 * Returns the cached dictionary for `locale`, falling back to `en` until the
 * locale chunk finishes loading.
 */
export function getLoadedDictionary(locale: Locale): Record<string, string> {
  return loadedDictionaries[locale] ?? en;
}

/**
 * Returns whether `locale`'s dictionary chunk is already loaded in memory.
 */
export function hasLocaleDictionary(locale: Locale): boolean {
  return Boolean(loadedDictionaries[locale]);
}

/**
 * Lazily imports and caches the dictionary chunk for `locale`.
 * Keeps `en` eager as the synchronous fallback so the initial bundle only ships
 * English strings instead of all 9 locales.
 */
export function loadLocaleDictionary(locale: Locale): Promise<Record<string, string>> {
  const cached = loadedDictionaries[locale];
  if (cached) {
    return Promise.resolve(cached);
  }
  const inFlight = pendingLocaleLoads[locale];
  if (inFlight) {
    return inFlight;
  }
  let loader: Promise<Record<string, string>>;
  switch (locale) {
    case 'zh-CN':
      loader = import('../lib/i18n/zh-CN').then((m) => m.zhCN);
      break;
    case 'zh-TW':
      loader = import('../lib/i18n/zh-TW').then((m) => m.zhTW);
      break;
    case 'ja':
      loader = import('../lib/i18n/ja').then((m) => m.ja);
      break;
    case 'ko':
      loader = import('../lib/i18n/ko').then((m) => m.ko);
      break;
    case 'ru':
      loader = import('../lib/i18n/ru').then((m) => m.ru);
      break;
    case 'es':
      loader = import('../lib/i18n/es').then((m) => m.es);
      break;
    case 'fr':
      loader = import('../lib/i18n/fr').then((m) => m.fr);
      break;
    case 'de':
      loader = import('../lib/i18n/de').then((m) => m.de);
      break;
    default:
      return Promise.resolve(en);
  }
  const tracked = loader
    .then((dict) => {
      loadedDictionaries[locale] = dict;
      return dict;
    })
    .finally(() => {
      delete pendingLocaleLoads[locale];
    });
  pendingLocaleLoads[locale] = tracked;
  return tracked;
}

/**
 * Synchronous lookup helper backed by cached dictionaries with `en` fallback.
 */
export function translate(locale: Locale, key: MessageKey): string {
  const dict = loadedDictionaries[locale];
  return dict?.[key] || en[key] || key;
}

export function isSupportedLocale(value: unknown): value is Locale {
  return typeof value === 'string' && (SUPPORTED_LOCALES as readonly string[]).includes(value);
}

export function normalizeLocaleTag(raw?: string | null): Locale | null {
  if (!raw) return null;
  const lower = raw.trim().replace(/_/g, '-').toLowerCase();
  if (!lower || lower === 'system') return null;
  if (
    lower.startsWith('zh-hant') ||
    lower.startsWith('zh-tw') ||
    lower.startsWith('zh-hk') ||
    lower.startsWith('zh-mo')
  ) {
    return 'zh-TW';
  }
  if (lower.startsWith('zh')) return 'zh-CN';
  if (lower.startsWith('ja')) return 'ja';
  if (lower.startsWith('ko')) return 'ko';
  if (lower.startsWith('ru')) return 'ru';
  if (lower.startsWith('es')) return 'es';
  if (lower.startsWith('fr')) return 'fr';
  if (lower.startsWith('de')) return 'de';
  if (lower.startsWith('en')) return 'en';
  return null;
}

export function detectSystemLocale(): Locale {
  try {
    const candidates =
      Array.isArray(navigator.languages) && navigator.languages.length > 0
        ? navigator.languages
        : [navigator.language || ''];
    for (const lang of candidates) {
      const matched = normalizeLocaleTag(lang);
      if (matched) return matched;
    }
  } catch {
    // ignore
  }
  return 'en';
}

export function detectInitialLocalePreference(): LocalePreference {
  try {
    const params = new URLSearchParams(window.location.search);
    const qLang = params.get('lang');
    if (qLang === 'system') return 'system';
    const qNorm = normalizeLocaleTag(qLang);
    if (qNorm) return qNorm;
  } catch {
    // ignore
  }
  try {
    const saved = localStorage.getItem('pebble.locale');
    if (saved === 'system') return 'system';
    if (isSupportedLocale(saved)) return saved;
    const savedNorm = normalizeLocaleTag(saved);
    if (savedNorm) return savedNorm;
  } catch {
    // ignore
  }
  return 'system';
}

export function resolveLocale(pref: LocalePreference): Locale {
  if (pref === 'system') return detectSystemLocale();
  return isSupportedLocale(pref) ? pref : 'en';
}

export function detectInitialLocale(): Locale {
  return resolveLocale(detectInitialLocalePreference());
}
