/**
 * Which of a contact's numbers or addresses a list row shows: the one the search matched,
 * else the first. A number typed the national way ("06 12 34") also matches "+33 6 12 34…".
 */
export function matchedValue(values: string[], term: string): string | undefined {
  const needle = term.trim().toLowerCase();
  if (!needle) return values[0];
  const digits = /^[\d\s+()./-]+$/.test(needle) ? needle.replace(/\D/g, '').replace(/^0+/, '') : '';
  return values.find(v => v.toLowerCase().includes(needle))
    ?? (digits ? values.find(v => v.replace(/\D/g, '').includes(digits)) : undefined)
    ?? values[0];
}
