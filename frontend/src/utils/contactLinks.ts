/** A mailto: link for an e-mail address, or undefined when the text is not one. */
export function mailtoHref(email: string): string | undefined {
  const address = email.trim();
  if (!/^[^\s@]+@[^\s@]+$/.test(address)) return undefined;
  // Encoded, so that a "?" or "&" in the address cannot add a subject or recipients.
  return `mailto:${address.split('@').map(encodeURIComponent).join('@')}`;
}

/**
 * A tel: link for a phone number as people write it, or undefined when there is nothing to
 * dial. Of several numbers in one field it dials the first.
 */
export function telHref(phone: string): string | undefined {
  // Up to a letter, an extension (";ext=12", "#12"), a line break or the "+" of a second number.
  const match = phone.match(/(?:[+(][+(\s]*)?\d[^+a-z,;#\r\n]*/i);
  if (!match) return undefined;

  // Only a label may come first ("Tel. 030…"): in "born 1984" the digits are no phone number.
  if (!/^\P{L}*(?:(?:\p{L}+[.:]+|tel)\s*)?$/iu.test(phone.slice(0, match.index))) return undefined;

  // Letters that spell part of the number ("555-CALL"): what is left of it is another number.
  const rest = phone.slice(match.index! + match[0].length);
  const spelled = /^[A-Z]{3}/.test(rest) || (/[\d-]$/.test(match[0]) && /^[a-z]/i.test(rest));
  if (spelled && !/^(x|ext)/i.test(rest)) return undefined;

  // "030 123456 / 0171 999999" is two numbers, "030 / 123456" an area code and its number.
  const [first] = match[0].split(/\s\/\s/);
  const number = (first.replace(/\D/g, '').length >= 8 ? first : match[0])
    // "+49 (0)30 1234": the zero is only dialled without the country code.
    .replace(/^([\s(]*(?:\+|00)[\d\s().-]*?)\(0\)/, '$1');
  const digits = number.replace(/\D/g, '');
  if (digits.length < 3) return undefined;
  return `tel:${/^\D*\+/.test(number) ? '+' : ''}${digits}`;
}
