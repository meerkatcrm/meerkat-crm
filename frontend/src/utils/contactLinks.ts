/** A mailto: link for an e-mail address, or undefined when the text is not one. */
export function mailtoHref(email: string): string | undefined {
  // Another app may have stored the address as a link already.
  const address = email.trim().replace(/^mailto:/i, '');
  if (!/^[^\s@]+@[^\s@]+$/.test(address)) return undefined;
  // Encoded, so that a "?" or "&" in the address cannot add a subject or recipients.
  return `mailto:${address.split('@').map(encodeURIComponent).join('@')}`;
}

/**
 * A tel: link for a phone number as people write it. Undefined when the text is not clearly
 * one number: no link is better than one that dials somebody else.
 */
export function telHref(phone: string): string | undefined {
  // Up to a letter, an extension (";ext=12", "#12"), a line break or the "+" of a second number.
  const match = phone.match(/(?:[+(][+(\s]*)?\d[^+a-z,;#\r\n]*/i);
  if (!match) return undefined;
  const before = phone.slice(0, match.index);
  const after = phone.slice(match.index! + match[0].length);

  // Only a label may come first ("Tel. 030…"): in "born 1984" the digits are no phone number.
  if (!/^\P{L}*(?:(?:\p{L}+[.:]+|tel)\s*)?$/iu.test(before)) return undefined;

  // Letters that spell part of the number ("555-CALL"), unlike a label ("(WORK)", "ext. 12").
  const spelled = (/\s$/.test(match[0]) && /^[A-Z]{3}/.test(after)) || (/[\d-]$/.test(match[0]) && /^[a-z]/i.test(after));
  if (spelled && !/^(x|ext)/i.test(after)) return undefined;

  // A second number: on a line of its own, or with more digits than an extension has.
  if (/[\r\n]\D*\d|(?:\d\D*){5}/.test(after)) return undefined;
  // "030 / 123456" is an area code and its number; other numbers around a " / " are two.
  const [areaCode, ...others] = match[0].split(/\s\/\s/);
  if (others.length > 0) {
    const oneNumber = others.length === 1 && /^\D*(?:\+|0)/.test(areaCode) && areaCode.replace(/\D/g, '').length <= 7
      && !/^\D*0/.test(others[0]);
    if (!oneNumber) return undefined;
  }

  // "+49 (0)30 1234": the zero is only dialled without the country code.
  const number = match[0].replace(/^([\s(]*(?:\+|00)[\d\s().-]*?)\(0\)/, '$1');
  const digits = number.replace(/\D/g, '');
  // Fewer than the 5 digits the server asks for, then a word: "1 800 flowers", not a label.
  if (digits.length < (/^[a-z]/i.test(after) ? 5 : 3)) return undefined;
  // A number has at most 15 digits (E.164), and "00" may come before them: more are two numbers.
  if (digits.length > (digits.startsWith('00') ? 17 : 15)) return undefined;
  return `tel:${/^\D*\+/.test(number) ? '+' : ''}${digits}`;
}

/** A link for a web address, or undefined when the text is not an http(s) one. */
export function webHref(value: string): string | undefined {
  const address = value.trim();
  if (!/^https?:\/\/\S+$/i.test(address)) return undefined;
  try {
    return new URL(address).href;
  } catch {
    return undefined;
  }
}

// How the services write their own names; a vCard has them in any case (LINKEDIN, github).
const SOCIAL_SERVICES: Record<string, string> = {
  linkedin: 'LinkedIn', github: 'GitHub', gitlab: 'GitLab', twitter: 'Twitter', x: 'X',
  facebook: 'Facebook', instagram: 'Instagram', mastodon: 'Mastodon', bluesky: 'Bluesky',
  youtube: 'YouTube', tiktok: 'TikTok', xing: 'XING', reddit: 'Reddit', threads: 'Threads',
  telegram: 'Telegram', snapchat: 'Snapchat', pinterest: 'Pinterest', tumblr: 'Tumblr',
  flickr: 'Flickr', myspace: 'Myspace', sinaweibo: 'Sina Weibo', diaspora: 'Diaspora',
};

/** The name of a social network as it is shown; one that is not known stays as the vCard has it. */
export function socialServiceName(service: string): string {
  return SOCIAL_SERVICES[service.trim().toLowerCase()] ?? service.trim();
}
