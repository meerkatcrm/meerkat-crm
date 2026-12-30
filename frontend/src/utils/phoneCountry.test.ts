import { expect, test } from 'vitest';
import { browserCountry, countryFlag, countryName } from './phoneCountry';

test('country helpers', () => {
  expect(countryFlag('FR')).toBe('🇫🇷');
  expect(countryFlag('001')).toBe('');
  expect(countryName('FR', 'en')).toBe('France');
  expect(browserCountry('fr-CH')).toBe('CH');
  expect(browserCountry('en')).toBe('');
});
