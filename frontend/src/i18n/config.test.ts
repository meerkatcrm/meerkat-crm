import { describe, test, expect, afterEach } from 'vitest';
import i18n from './config';
import en from './locales/en.json';
import de from './locales/de.json';

describe('i18n config', () => {
  afterEach(async () => {
    await i18n.changeLanguage('en');
  });

  test('English is there without loading anything', () => {
    expect(i18n.hasResourceBundle('en', 'translation')).toBe(true);
    expect(i18n.t('login.title')).toBe(en.login.title);
  });

  test('another language is loaded when it is first used', async () => {
    expect(i18n.hasResourceBundle('de', 'translation')).toBe(false);

    await i18n.changeLanguage('de');

    expect(i18n.t('settings.language.label')).toBe(de.settings.language.label);
    expect(de.settings.language.label).not.toBe(en.settings.language.label);
  });

  test('every locale file is a supported language', () => {
    expect(i18n.options.supportedLngs).toEqual(expect.arrayContaining(['en', 'de', 'es', 'fr', 'it', 'zh']));
  });

  test('a language without a file falls back to English', async () => {
    await i18n.changeLanguage('pt');

    expect(i18n.resolvedLanguage).toBe('en');
    expect(i18n.t('login.title')).toBe(en.login.title);
  });
});
