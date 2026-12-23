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
  ['0049 1234 567890123', 'tel:00491234567890123'],
  ['(+49) 30 123456', 'tel:+4930123456'],
  ['+ 49 30 123456', 'tel:+4930123456'],
  ['+49-(0)30-123456', 'tel:+4930123456'],
  ['(+49) (0)30 123456', 'tel:+4930123456'],
  ['0049 (0)30 123456', 'tel:004930123456'],
  ['030 / 123456', 'tel:030123456'],
  ['+49 4102 / 123456', 'tel:+494102123456'],
  ['Tel. 030 123456 (office)', 'tel:030123456'],
  ['030 123456 (WORK)', 'tel:030123456'],
  ['Büro: 030 123456', 'tel:030123456'],
  ['Tel 030 123456', 'tel:030123456'],
  ['Tel.: +49 30 123456', 'tel:+4930123456'],
  ['030 123456 Büro', 'tel:030123456'],
  ['+1 555 010 0000 EXT 12', 'tel:+15550100000'],
])('dials %s as %s', (phone, href) => {
  expect(telHref(phone)).toBe(href);
});

test.each(['', 'unknown', '-', '12', '1-800-555-CALL', '1 800 555 CALL', '1-800-55-pizza', '1-800-FLOWERS', '1 800 flowers', 'born 1984', 'call the office, room 404', 'ask Tom (2 kids) at 555-1234'])('does not link %j as a phone number', (phone) => {
  expect(telHref(phone)).toBeUndefined();
});

test.each([
  '+49 30 123456 / +49 171 999999',
  '030 123456 / 0171 999999',
  '030 1234 / 0171 999999',
  '030 123456, 0171 999999',
  '030 123456 or 0171 999999',
  '030 123456 | 0171 999999',
  '030 123456-0171 9999',
  '030 123456\n0171 999999',
  '030\n123456',
  '110 / 112',
])('does not pick one of the numbers in %j', (phone) => {
  expect(telHref(phone)).toBeUndefined();
});

test.each([
  ['anna@example.com', 'mailto:anna@example.com'],
  [' anna+crm@example.com ', 'mailto:anna%2Bcrm@example.com'],
  ['mailto:anna@example.com', 'mailto:anna@example.com'],
  ['50%40off@example.com', 'mailto:50%2540off@example.com'],
  ['a?bcc=x&y@example.com', 'mailto:a%3Fbcc%3Dx%26y@example.com'],
])('writes to %s', (email, href) => {
  expect(mailtoHref(email)).toBe(href);
});

test.each(['', 'anna', 'anna @example.com', 'a@b@c'])('does not link %j as an e-mail address', (email) => {
  expect(mailtoHref(email)).toBeUndefined();
});
