import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';
import LanguageDetector from 'i18next-browser-languagedetector';
import enTranslations from './locales/en.json';

// English is the fallback and ships with the app. Every other language is a file
// of its own, fetched when it is first used, so nobody downloads all six.
const lazyLocales = import.meta.glob<{ default: Record<string, unknown> }>([
  './locales/*.json',
  '!./locales/en.json',
]);
const languageOf = (path: string) => path.slice('./locales/'.length, -'.json'.length);

i18n
  .use({
    type: 'backend' as const,
    read(
      language: string,
      _namespace: string,
      done: (error: unknown, translations?: Record<string, unknown>) => void
    ) {
      const load = lazyLocales[`./locales/${language}.json`];
      if (!load) {
        done(new Error(`No translations for "${language}"`));
        return;
      }
      load().then(locale => done(null, locale.default), done);
    },
  })
  .use(LanguageDetector)
  .use(initReactI18next)
  .init({
    resources: {
      en: {
        translation: enTranslations
      }
    },
    // Without this the bundled English would switch the lazy loading off.
    partialBundledLanguages: true,
    supportedLngs: ['en', ...Object.keys(lazyLocales).map(languageOf)],
    fallbackLng: 'en',
    load: 'languageOnly',
    debug: false,
    interpolation: {
      escapeValue: false
    },
    detection: {
      order: ['localStorage', 'navigator'],
      caches: ['localStorage']
    }
  });

export default i18n;
