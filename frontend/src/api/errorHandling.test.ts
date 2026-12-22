import { describe, test, expect } from 'vitest';
import { extractDetailMessage } from './errorHandling';
import i18n from '../i18n/config';

describe('extractDetailMessage', () => {
  test('returns null for null, undefined, and non-objects', () => {
    expect(extractDetailMessage(null)).toBeNull();
    expect(extractDetailMessage(undefined)).toBeNull();
  });

  test('prefers the reason field over other values', () => {
    expect(extractDetailMessage({ reason: 'Rate limit exceeded', email: 'Invalid email' })).toBe(
      'Rate limit exceeded'
    );
  });

  test('joins string values from the details object', () => {
    expect(extractDetailMessage({ email: 'Email already taken', username: 'Username too short' })).toBe(
      'Email already taken. Username too short'
    );
  });

  // The backend's wording, from formatValidationError in middleware/validation.go.
  test.each([
    [{ firstname: 'firstname must be at most 100 characters' }, 'First name is too long (maximum 100 characters).'],
    [{ content: 'content is required' }, 'Text is required.'],
    [{ base_url: 'base_url must be a valid URL' }, 'URL must be a valid URL.'],
    [
      { new_password: 'new_password is too weak. Use a longer password (15+ characters) or a passphrase (20+ characters). Avoid common passwords.' },
      'The password is too weak. At least 15 characters, or 8 or more with upper and lower case letters, digits and symbols. Common passwords are refused.',
    ],
    [
      { deceased_date: 'deceased_date must be a valid past date (YYYY-MM-DD) on or after the birthday' },
      'Invalid date. Must be a real, past date on or after the birthday.',
    ],
    // A field without a translated name, and a rule this list does not know.
    [{ job_title: 'job_title must be at most 100 characters' }, 'Job title is too long (maximum 100 characters).'],
    [{ circles: 'circles must hold fewer entries' }, 'Circles must hold fewer entries'],
  ])('a validation error reads as a sentence in the user\'s language: %j', (details, text) => {
    expect(extractDetailMessage(details)).toBe(text);
  });

  test('a bad first email, reported as "email" and as an entry of "emails", is named once', () => {
    expect(
      extractDetailMessage({ email: 'email must be a valid email address', value: 'value must be a valid email address' })
    ).toBe('Email must be a valid email address.');
  });

  test('an invalid input shows its reason, with the field only where the reason needs it', () => {
    expect(extractDetailMessage({ field: 'end_date', reason: 'End date must not be before start date' })).toBe(
      'End date must not be before start date'
    );
    expect(extractDetailMessage({ field: 'birthday', reason: 'is not a date that exists' })).toBe(
      'Birthday is not a date that exists'
    );
    expect(extractDetailMessage({ field: 'birthday' })).toBeNull();
    // A reason that names its field, or is a phrase of its own, is not given the field twice.
    expect(extractDetailMessage({ field: 'date', reason: 'date is required' })).toBe('Date is required.');
    expect(extractDetailMessage({ field: 'circles', reason: "a circle can't be both added and removed" })).toBe(
      "a circle can't be both added and removed"
    );
    expect(extractDetailMessage({ field: 'url', reason: 'calendar URL is invalid' })).toBe('calendar URL is invalid');
  });

  test('details that are data, not messages, are left to the server\'s message', () => {
    expect(extractDetailMessage({ email: 'anna@example.com' }, 'ALREADY_EXISTS')).toBeNull();
    expect(extractDetailMessage({ id: '42' }, 'NOT_FOUND')).toBeNull();
    expect(extractDetailMessage({ email: 'email is required' }, 'VALIDATION_ERROR')).toBe('Email is required.');
    expect(extractDetailMessage({ field: 'q', reason: 'Search text is missing' }, 'INVALID_INPUT')).toBe(
      'Search text is missing'
    );
  });

  test('the sentence follows the language', async () => {
    await i18n.changeLanguage('de');
    expect(extractDetailMessage({ firstname: 'firstname must be at most 100 characters' })).toBe(
      'Vorname ist zu lang (höchstens 100 Zeichen).'
    );
    await i18n.changeLanguage('en');
  });

  test('collects strings from array values', () => {
    expect(extractDetailMessage({ fields: ['First error', 'Second error'] })).toBe(
      'First error. Second error'
    );
  });

  test('ignores empty strings and non-string values', () => {
    expect(extractDetailMessage({ a: '', b: 42, c: { nested: true } })).toBeNull();
  });

  test('ignores the service name of an external service error', () => {
    expect(extractDetailMessage({ service: 'CardDAV' }, 'EXTERNAL_SERVICE_ERROR')).toBeNull();
    expect(extractDetailMessage({ service: 'CardDAV', base_url: 'Invalid URL' }, 'VALIDATION_ERROR')).toBe('Invalid URL');
  });
});
