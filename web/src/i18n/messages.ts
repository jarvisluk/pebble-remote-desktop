import { de } from '../lib/i18n/de';
import { en } from '../lib/i18n/en';
import { es } from '../lib/i18n/es';
import { fr } from '../lib/i18n/fr';
import { ja } from '../lib/i18n/ja';
import { ko } from '../lib/i18n/ko';
import { ru } from '../lib/i18n/ru';
import { zhCN } from '../lib/i18n/zh-CN';
import { zhTW } from '../lib/i18n/zh-TW';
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

export const dictionaries: Record<Locale, Record<string, string>> = {
  en,
  'zh-CN': zhCN,
  'zh-TW': zhTW,
  ja,
  ko,
  ru,
  es,
  fr,
  de,
};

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
