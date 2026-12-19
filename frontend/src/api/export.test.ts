import { describe, expect, it } from 'vitest';
import { filenameFromDisposition } from './export';

describe('filenameFromDisposition', () => {
  it('prefers the name as written over the ASCII one', () => {
    const header = "attachment; filename=zo-m-ller.vcf; filename*=UTF-8''Zo%C3%AB%20M%C3%BCller.vcf";
    expect(filenameFromDisposition(header, 'contact-1.vcf')).toBe('Zoë Müller.vcf');
  });

  it('reads a plain file name, quoted or not', () => {
    expect(filenameFromDisposition('attachment; filename=meerkat-export-2026-01-02.csv', 'x')).toBe('meerkat-export-2026-01-02.csv');
    expect(filenameFromDisposition('attachment; filename="a b.vcf"', 'x')).toBe('a b.vcf');
  });

  it('falls back to the plain name when the encoded one cannot be read, and to the default without a header', () => {
    expect(filenameFromDisposition("attachment; filename=ada.vcf; filename*=UTF-8''%E0%A4%A", 'x')).toBe('ada.vcf');
    expect(filenameFromDisposition(null, 'contact-1.vcf')).toBe('contact-1.vcf');
    expect(filenameFromDisposition('attachment', 'contact-1.vcf')).toBe('contact-1.vcf');
  });
});
