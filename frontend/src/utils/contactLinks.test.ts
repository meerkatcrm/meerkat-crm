import { test, expect } from 'vitest';
import { mailtoHref, telHref } from './contactLinks';

test.each([
  ['+49 30 123456', 'tel:+4930123456'],
  ['(030) 123-456', 'tel:030123456'],
  ['030/123 456', 'tel:030123456'],
  ['+49 (0)30 123456', 'tel:+4930123456'],
  ['+1 (555) 010-0000', 'tel:+15550100000'],
  ['+1 555 010 0000 ext. 12', 'tel:+15550100000'],
  ['+1 555 010 0000x12', 'tel:+15550100000'],
  ['tel:+4930123456;ext=5', 'tel:+4930123456'],
  ['112', 'tel:112'],
])('dials %s as %s', (phone, href) => {
  expect(telHref(phone)).toBe(href);
});

test.each(['', 'unknown', '-', '12'])('does not link %j as a phone number', (phone) => {
  expect(telHref(phone)).toBeUndefined();
});

test.each([
  ['anna@example.com', 'mailto:anna@example.com'],
  [' anna+crm@example.com ', 'mailto:anna%2Bcrm@example.com'],
  ['a?bcc=x&y@example.com', 'mailto:a%3Fbcc%3Dx%26y@example.com'],
])('writes to %s', (email, href) => {
  expect(mailtoHref(email)).toBe(href);
});

test.each(['', 'anna', 'anna @example.com', 'a@b@c'])('does not link %j as an e-mail address', (email) => {
  expect(mailtoHref(email)).toBeUndefined();
});
