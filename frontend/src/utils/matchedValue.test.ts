import { test, expect } from 'vitest';
import { matchedValue } from './matchedValue';

test.each([
  [['a@x.org', 'Bob@Work.org'], 'work', 'Bob@Work.org'],
  [['+4930123456', '+33612345678'], '06 12 34', '+33612345678'],
  [['a@x.org', 'b@x.org'], 'zoe', 'a@x.org'],
  [['a@x.org', 'b@x.org'], '', 'a@x.org'],
  [['+4930123456', '+33612345678'], '0', '+4930123456'],
  [[], 'zoe', undefined],
])('%j searched for %j shows %s', (values, term, shown) => {
  expect(matchedValue(values, term)).toBe(shown);
});
