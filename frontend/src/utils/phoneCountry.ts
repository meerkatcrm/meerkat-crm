export function countryFlag(region: string): string {
  if (!/^[A-Z]{2}$/.test(region)) return '';
  return String.fromCodePoint(...[...region].map((c) => 0x1f1e6 + c.charCodeAt(0) - 65));
}

export function countryName(region: string, language: string): string {
  try {
    return new Intl.DisplayNames([language], { type: 'region' }).of(region) ?? region;
  } catch {
    return region;
  }
}

export function browserCountry(language: string = navigator.language): string {
  try {
    return new Intl.Locale(language).region ?? '';
  } catch {
    return '';
  }
}
