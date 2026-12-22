// Shared error handling utilities for API responses
import i18n from '../i18n/config';

export type ErrorDetails = Record<string, unknown> | undefined | null;

// Detail keys that name something instead of describing the error. The backend's external
// service errors carry {"service": "CardDAV"}, and an invalid input names its field beside
// the reason; shown alone, either hides the real message.
const NON_MESSAGE_KEYS = new Set(['service', 'field']);

// The backend's validation messages (formatValidationError in middleware/validation.go)
// are English and open with the JSON field name: "firstname must be at most 100
// characters". Each rule is told by what follows the name, and shown in the user's language.
const VALIDATION_RULES: [RegExp, string][] = [
  [/^is required$/, 'required'],
  [/^must be a valid email address$/, 'email'],
  [/^must be at least (\d+) characters$/, 'min'],
  [/^must be at most (\d+) characters$/, 'max'],
  [/^must be a valid phone number$/, 'phone'],
  [/^must be in YYYY-MM-DD format/, 'birthday'],
  [/^must be a valid past date/, 'deceasedDate'],
  [/^is too weak\./, 'password'],
  [/^cannot contain duplicate circles$/, 'uniqueCircles'],
  [/^cannot contain the @ character$/, 'noAtSign'],
  [/^must be a valid URL$/, 'url'],
  [/^uses an unsafe URL scheme$/, 'safeUrl'],
  [/^is invalid$/, 'invalid'],
];

// Fields that share a label with another one.
const FIELD_ALIASES: Record<string, string> = {
  new_password: 'password',
  current_password: 'password',
  base_url: 'url',
};

// The name a user knows a field by; for one without a translation, its JSON name in words.
function fieldLabel(field: string): string {
  const words = field.replace(/_/g, ' ');
  return i18n.t(`validation.fields.${FIELD_ALIASES[field] ?? field}`, {
    defaultValue: words.charAt(0).toUpperCase() + words.slice(1),
  });
}

const sentence = (text: string) => (/[.!?。！？]$/.test(text) ? text : `${text}.`);

// One entry of a validation error's details as a sentence for the user.
function fieldMessage(field: string, message: string): string {
  if (!message.startsWith(`${field} `)) {
    return message; // not the validator's wording: the backend wrote a sentence itself
  }
  const rest = message.slice(field.length + 1);
  for (const [pattern, rule] of VALIDATION_RULES) {
    const match = pattern.exec(rest);
    if (match) {
      // An entry of a list of emails or phone numbers is reported as "value".
      const named = field === 'value' && (rule === 'email' || rule === 'phone') ? rule : field;
      return i18n.t(`validation.${rule}`, { field: fieldLabel(named), n: match[1] });
    }
  }
  return `${fieldLabel(field)} ${rest}`;
}

// A reason that goes on from its field's name: "is not a date that exists", "must not be blank".
const CONTINUES_FIELD = /^(is|are|must|cannot|can't|uses|has|does) /;

// What an error response's details say, as text for the user, or null if they say nothing.
// Only a validation error's details are messages, one per field. Other errors carry
// data there, such as the id that was not found or the email that is taken; of
// those only a "reason" is text. Without a code, the details are taken as messages.
export function extractDetailMessage(details: ErrorDetails, code?: string): string | null {
  if (!details || typeof details !== 'object') {
    return null;
  }

  const normalized = details as Record<string, unknown>;

  const reason = normalized.reason;
  if (typeof reason === 'string' && reason.trim().length > 0) {
    // "is not a date that exists" needs its field; "End date must not be before start
    // date" and "a circle can't be both added and removed" stand alone.
    const text = reason.trim();
    const field = typeof normalized.field === 'string' ? normalized.field : '';
    if (field && text.startsWith(`${field} `)) {
      return fieldMessage(field, text);
    }
    return field && CONTINUES_FIELD.test(text) ? `${fieldLabel(field)} ${text}` : text;
  }
  if (code !== undefined && code !== 'VALIDATION_ERROR') {
    return null;
  }

  // A set: the same mistake is reported once, though a contact's first email fails
  // both as "email" and as an entry of "emails".
  const messages = new Set<string>();

  Object.entries(normalized).forEach(([key, value]) => {
    if (NON_MESSAGE_KEYS.has(key)) {
      return;
    }
    (Array.isArray(value) ? value : [value]).forEach((item) => {
      if (typeof item === 'string' && item.trim().length > 0) {
        messages.add(fieldMessage(key, item.trim()));
      }
    });
  });

  if (messages.size === 0) {
    return null;
  }
  const list = [...messages];
  return list.map((message, i) => (i < list.length - 1 ? sentence(message) : message)).join(' ');
}
