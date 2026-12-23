/** A mailto: link for an e-mail address, or undefined when the text is not one. */
export function mailtoHref(email: string): string | undefined {
  const address = email.trim();
  if (!/^[^\s@]+@[^\s@]+$/.test(address)) return undefined;
  // Encoded, so that a "?" or "&" in the address cannot add a subject or recipients.
  return `mailto:${encodeURIComponent(address).replace('%40', '@')}`;
}

/** A tel: link for a phone number as people write it, or undefined when there is nothing to dial. */
export function telHref(phone: string): string | undefined {
  const number = phone
    // "+49 (0)30 1234": the zero is only dialled without the country code.
    .replace(/(\+[\d\s]*)\(0\)/, '$1')
    // Up to an extension ("ext. 12", "x12", ";ext=12"), whose digits are not part of the number.
    .match(/\+?[\d(][^a-z,;#]*/i)?.[0];
  if (!number) return undefined;
  const digits = number.replace(/\D/g, '');
  if (digits.length < 3) return undefined;
  return `tel:${number.startsWith('+') ? '+' : ''}${digits}`;
}
