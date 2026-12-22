import { describe, test, expect, beforeEach, afterEach, vi } from 'vitest';
import {
  calculateAgeFromBirthday,
  calculateAgeAtDate,
  DateFormat,
  formatDateWithFormat,
  formatDateRangeWithFormat,
  formatDateTimeWithFormat,
  formatInstantDateWithFormat,
  parseDateInputWithFormat,
  formatBirthdayWithFormat,
  formatBirthdayForInputWithFormat,
  parseBirthdayInputWithFormat,
  autoFormatBirthdayInputWithFormat,
  parsePartialDateInputWithFormat,
} from './DateFormatProvider';

describe('formatDateWithFormat', () => {
  test('formats ISO dates in EU and US styles', () => {
    expect(formatDateWithFormat('2026-06-11', 'eu') ).toBe('11.06.2026');
    expect(formatDateWithFormat('2026-06-11', 'us') ).toBe('06/11/2026');
    expect(formatDateWithFormat('2026-06-11', 'iso')).toBe('2026-06-11');
  });

  test('keeps partial dates at their precision in every format', () => {
    expect(formatDateWithFormat('2026-06', 'eu')).toBe('06.2026');
    expect(formatDateWithFormat('2026-06', 'us')).toBe('06/2026');
    expect(formatDateWithFormat('2026-06', 'iso')).toBe('2026-06');
    expect(formatDateWithFormat('2026', 'eu')).toBe('2026');
  });

  test('returns empty string for empty input', () => {
    expect(formatDateWithFormat('', 'eu')).toBe('');
  });

  test('returns unparseable input unchanged', () => {
    expect(formatDateWithFormat('not-a-date', 'eu')).toBe('not-a-date');
  });
});

describe('formatDateRangeWithFormat', () => {
  const start = '2026-07-10T00:00:00Z';

  test('is a single date without an end, or with an end on the same day', () => {
    expect(formatDateRangeWithFormat(start, null, 'eu')).toBe('10.07.2026');
    expect(formatDateRangeWithFormat(start, undefined, 'us')).toBe('07/10/2026');
    expect(formatDateRangeWithFormat(start, '2026-07-10T00:00:00Z', 'iso')).toBe('2026-07-10');
  });

  test('leaves out the month and year that both days share', () => {
    expect(formatDateRangeWithFormat(start, '2026-07-14T00:00:00Z', 'eu')).toBe('10.–14.07.2026');
    expect(formatDateRangeWithFormat(start, '2026-08-02T00:00:00Z', 'eu')).toBe('10.07.–02.08.2026');
    expect(formatDateRangeWithFormat(start, '2026-07-14T00:00:00Z', 'us')).toBe('07/10–14/2026');
    expect(formatDateRangeWithFormat(start, '2026-08-02T00:00:00Z', 'us')).toBe('07/10–08/02/2026');
  });

  test('writes both dates in full across years and in the ISO format', () => {
    expect(formatDateRangeWithFormat('2026-12-30T00:00:00Z', '2027-01-02T00:00:00Z', 'eu')).toBe('30.12.2026 – 02.01.2027');
    expect(formatDateRangeWithFormat(start, '2026-07-14T00:00:00Z', 'iso')).toBe('2026-07-10 – 2026-07-14');
  });
});

describe('formatDateTimeWithFormat', () => {
  test('uses the preferred date format with the local time', () => {
    const local = new Date(2026, 2, 5, 9, 7).toISOString();
    expect(formatDateTimeWithFormat(local, 'eu')).toBe('05.03.2026 09:07');
    expect(formatDateTimeWithFormat(local, 'us')).toBe('03/05/2026 09:07');
    expect(formatDateTimeWithFormat(local, 'iso')).toBe('2026-03-05 09:07');
  });

  test('empty and unparseable values do not become "Invalid Date"', () => {
    expect(formatDateTimeWithFormat('', 'eu')).toBe('');
    expect(formatDateTimeWithFormat('sometime', 'eu')).toBe('sometime');
  });
});

describe('formatInstantDateWithFormat', () => {
  test('shows the local calendar day of a timestamp, even where UTC is on another day', () => {
    // Just after and just before local midnight: in any timezone but UTC one of
    // the two falls on a different UTC day.
    const early = new Date(2026, 2, 5, 0, 30).toISOString();
    const late = new Date(2026, 2, 5, 23, 30).toISOString();
    for (const instant of [early, late]) {
      expect(formatInstantDateWithFormat(instant, 'eu')).toBe('05.03.2026');
      expect(formatInstantDateWithFormat(instant, 'us')).toBe('03/05/2026');
      expect(formatInstantDateWithFormat(instant, 'iso')).toBe('2026-03-05');
    }
  });

  test('empty and unparseable values do not become "Invalid Date"', () => {
    expect(formatInstantDateWithFormat('', 'eu')).toBe('');
    expect(formatInstantDateWithFormat('sometime', 'eu')).toBe('sometime');
  });
});

describe('parseDateInputWithFormat', () => {
  test.each<[string, DateFormat]>([
    ['31.02.2026', 'eu'],
    ['31.04.2026', 'eu'],
    ['29.02.2026', 'eu'],
    ['02/31/2026', 'us'],
    ['2026-02-31', 'iso'],
  ])('%s does not exist in %s format', (input, format) => {
    expect(parseDateInputWithFormat(input, format)).toBeNull();
  });

  test('a leap day is accepted in a leap year', () => {
    expect(parseDateInputWithFormat('29.02.2028', 'eu')).toBe('2028-02-29');
  });
});

describe('parsePartialDateInputWithFormat', () => {
  test.each([
    ['eu', '15.3.2020', '2020-03-15'],
    ['eu', '3.2020', '2020-03'],
    ['us', '3/15/2020', '2020-03-15'],
    ['us', '03/2020', '2020-03'],
    ['iso', '2020-3', '2020-03'],
    ['eu', '2020', '2020'],
    ['us', '2020-03-15', '2020-03-15'],
    ['eu', '', ''],
  ] as const)('%s parses %s to %s', (format, input, expected) => {
    expect(parsePartialDateInputWithFormat(input, format)).toBe(expected);
  });

  test.each([
    ['eu', '13.2020'],
    ['eu', '03/2020'],
    ['eu', '31.02.2020'],
    ['us', '03.2020'],
    ['iso', '03.2020'],
    ['iso', '2020-13'],
    ['eu', '20'],
  ] as const)('%s rejects %s', (format, input) => {
    expect(parsePartialDateInputWithFormat(input, format)).toBeNull();
  });
});

describe('formatBirthdayWithFormat', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 5, 11)); // 2026-06-11
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  test('formats full birthdays in EU and US styles', () => {
    expect(formatBirthdayWithFormat('1990-04-30', 'eu') ).toBe('30.04.1990');
    expect(formatBirthdayWithFormat('1990-04-30', 'us') ).toBe('04/30/1990');
    expect(formatBirthdayWithFormat('1990-04-30', 'iso')).toBe('1990-04-30');
  });

  test('formats year-less birthdays', () => {
    expect(formatBirthdayWithFormat('--04-30', 'eu') ).toBe('30.04.');
    expect(formatBirthdayWithFormat('--04-30', 'us') ).toBe('04/30');
    expect(formatBirthdayWithFormat('--04-30', 'iso')).toBe('04-30');
  });

  test('appends the age when requested', () => {
    expect(formatBirthdayWithFormat('1990-04-30', 'eu', true) ).toBe('30.04.1990 (36)');
    expect(formatBirthdayWithFormat('1990-04-30', 'us', true) ).toBe('04/30/1990 (36)');
    expect(formatBirthdayWithFormat('1990-04-30', 'iso', true)).toBe('1990-04-30 (36)');
  });

  test('age accounts for a birthday later in the year', () => {
    expect(formatBirthdayWithFormat('1990-12-31', 'eu', true) ).toBe('31.12.1990 (35)');
    expect(formatBirthdayWithFormat('1990-12-31', 'us', true) ).toBe('12/31/1990 (35)');
    expect(formatBirthdayWithFormat('1990-12-31', 'iso', true)).toBe('1990-12-31 (35)');
  });

  test('returns unrecognized values unchanged', () => {
    expect(formatBirthdayWithFormat('whenever', 'eu')).toBe('whenever');
  });
});

describe('calculateAgeFromBirthday', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 5, 11)); // 2026-06-11
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  test('calculates age for a past birthday this year', () => {
    expect(calculateAgeFromBirthday('1990-04-30')).toBe(36);
  });

  test('calculates age for an upcoming birthday this year', () => {
    expect(calculateAgeFromBirthday('1990-12-31')).toBe(35);
  });

  test('returns null for year-less and invalid birthdays', () => {
    expect(calculateAgeFromBirthday('--04-30')).toBeNull();
    expect(calculateAgeFromBirthday('')).toBeNull();
    expect(calculateAgeFromBirthday('30.04.1990')).toBeNull();
  });

  test('returns null for future birth years', () => {
    expect(calculateAgeFromBirthday('2030-01-01')).toBeNull();
  });
});

describe('calculateAgeAtDate', () => {
  test('computes age at a full date', () => {
    expect(calculateAgeAtDate('1990-05-01', '2020-01-15')).toBe(29);
  });

  test('adjusts down when death date is before the birthday that year', () => {
    expect(calculateAgeAtDate('1990-05-01', '2020-04-30')).toBe(29);
  });

  test('adjusts up when death date is on or after the birthday that year', () => {
    expect(calculateAgeAtDate('1990-05-01', '2020-05-01')).toBe(30);
  });

  test('returns null when birthday has no year', () => {
    expect(calculateAgeAtDate('--05-01', '2020-01-15')).toBeNull();
  });

  test('returns null when birthday is empty', () => {
    expect(calculateAgeAtDate('', '2020-01-15')).toBeNull();
  });

  test('returns null when the target date is empty', () => {
    expect(calculateAgeAtDate('1990-05-01', '')).toBeNull();
  });

  test('returns null when the target date is malformed', () => {
    expect(calculateAgeAtDate('1990-05-01', 'not-a-date')).toBeNull();
  });
});

describe('formatBirthdayForInputWithFormat', () => {
  test('converts ISO birthdays to the editable display format', () => {
    expect(formatBirthdayForInputWithFormat('1990-04-30', 'eu') ).toBe('30.04.1990');
    expect(formatBirthdayForInputWithFormat('1990-04-30', 'us') ).toBe('04/30/1990');
    expect(formatBirthdayForInputWithFormat('1990-04-30', 'iso')).toBe('1990-04-30');
    expect(formatBirthdayForInputWithFormat('--04-30', 'eu') ).toBe('30.04.');
    expect(formatBirthdayForInputWithFormat('--04-30', 'us') ).toBe('04/30');
    expect(formatBirthdayForInputWithFormat('--04-30', 'iso')).toBe('04-30');
  });

  test('returns empty and unrecognized input unchanged', () => {
    expect(formatBirthdayForInputWithFormat('', 'eu')).toBe('');
    expect(formatBirthdayForInputWithFormat('whenever', 'eu')).toBe('whenever');
  });
});

describe('parseBirthdayInputWithFormat', () => {
  test('parses EU full dates and pads day/month', () => {
    expect(parseBirthdayInputWithFormat('30.04.1990', 'eu')).toBe('1990-04-30');
    expect(parseBirthdayInputWithFormat('1.4.1990', 'eu')).toBe('1990-04-01');
  });

  test('parses EU year-less dates with and without trailing dot', () => {
    expect(parseBirthdayInputWithFormat('30.04.', 'eu')).toBe('--04-30');
    expect(parseBirthdayInputWithFormat('30.04', 'eu')).toBe('--04-30');
  });

  test('parses US full and year-less dates', () => {
    expect(parseBirthdayInputWithFormat('04/30/1990', 'us')).toBe('1990-04-30');
    expect(parseBirthdayInputWithFormat('04/30', 'us')).toBe('--04-30');
  });

  test('accepts ISO input directly regardless of format', () => {
    expect(parseBirthdayInputWithFormat('1990-04-30', 'eu')).toBe('1990-04-30');
    expect(parseBirthdayInputWithFormat('--04-30', 'us')).toBe('--04-30');
  });

  test('returns empty string for empty input', () => {
    expect(parseBirthdayInputWithFormat('', 'eu')).toBe('');
    expect(parseBirthdayInputWithFormat('   ', 'eu')).toBe('');
  });

  test('rejects out-of-range and malformed input', () => {
    expect(parseBirthdayInputWithFormat('32.01.1990', 'eu') ).toBeNull();
    expect(parseBirthdayInputWithFormat('30.13.1990', 'eu') ).toBeNull();
    expect(parseBirthdayInputWithFormat('13/30/1990', 'us') ).toBeNull();
    expect(parseBirthdayInputWithFormat('13/31/1990', 'us') ).toBeNull();
    expect(parseBirthdayInputWithFormat('1990-13-31', 'iso')).toBeNull();
    expect(parseBirthdayInputWithFormat('hello', 'eu')).toBeNull();
    // Wrong separator for the active format
    expect(parseBirthdayInputWithFormat('04/30/1990', 'eu')).toBeNull();
  });

  test('rejects a day that does not exist', () => {
    expect(parseBirthdayInputWithFormat('30.02.1990', 'eu')).toBeNull();
    expect(parseBirthdayInputWithFormat('31.04.', 'eu')).toBeNull();
    expect(parseBirthdayInputWithFormat('02/29/1991', 'us')).toBeNull();
    expect(parseBirthdayInputWithFormat('--04-31', 'iso')).toBeNull();
    expect(parseBirthdayInputWithFormat('29.02.1992', 'eu')).toBe('1992-02-29');
    expect(parseBirthdayInputWithFormat('29.02.', 'eu')).toBe('--02-29');
  });

  test('accepts a birthday in the future: an expected date of birth', () => {
    const nextYear = new Date().getFullYear() + 1;
    expect(parseBirthdayInputWithFormat(`01.01.${nextYear}`, 'eu')).toBe(`${nextYear}-01-01`);
  });
});

describe('autoFormatBirthdayInputWithFormat keeps what is not a date', () => {
  test('letters stay as typed, so that saving reports them', () => {
    expect(autoFormatBirthdayInputWithFormat('t', '', 'eu')).toBe('t');
    expect(autoFormatBirthdayInputWithFormat('tomorrow', 'tomorro', 'eu')).toBe('tomorrow');
    expect(autoFormatBirthdayInputWithFormat('1 May', '1 Ma', 'us')).toBe('1 May');
    expect(parseBirthdayInputWithFormat('tomorrow', 'eu')).toBeNull();
  });
});

describe('autoFormatBirthdayInputWithFormat', () => {
  test('inserts separators while typing in EU format', () => {
    expect(autoFormatBirthdayInputWithFormat('3', '', 'eu')).toBe('3');
    expect(autoFormatBirthdayInputWithFormat('30', '3', 'eu')).toBe('30');
    expect(autoFormatBirthdayInputWithFormat('304', '30', 'eu')).toBe('30.4');
    expect(autoFormatBirthdayInputWithFormat('30.41', '30.4', 'eu')).toBe('30.41');
    expect(autoFormatBirthdayInputWithFormat('30.411', '30.41', 'eu')).toBe('30.41.1');
  });

  test('uses slashes in US format', () => {
    expect(autoFormatBirthdayInputWithFormat('043', '04', 'us')).toBe('04/3');
  });

  test('strips a trailing separator after deleting a digit', () => {
    expect(autoFormatBirthdayInputWithFormat('30.', '30.4', 'eu')).toBe('30');
  });

  test('keeps a manually typed separator at a boundary', () => {
    expect(autoFormatBirthdayInputWithFormat('30.', '30', 'eu')).toBe('30.');
  });

  test('leaves an ISO year untouched while it is being typed', () => {
    expect(autoFormatBirthdayInputWithFormat('1', '', 'iso')).toBe('1');
    expect(autoFormatBirthdayInputWithFormat('19', '1', 'iso')).toBe('19');
    expect(autoFormatBirthdayInputWithFormat('199', '19', 'iso')).toBe('199');
    expect(autoFormatBirthdayInputWithFormat('1990', '199', 'iso')).toBe('1990');
    expect(autoFormatBirthdayInputWithFormat('19900', '1990', 'iso')).toBe('1990-0');
    expect(autoFormatBirthdayInputWithFormat('1990-04', '1990-0', 'iso')).toBe('1990-04');
    expect(autoFormatBirthdayInputWithFormat('1990-043', '1990-04', 'iso')).toBe('1990-04-3');
    expect(autoFormatBirthdayInputWithFormat('1990-04-30', '1990-04-3', 'iso')).toBe('1990-04-30');
  });

  test('preserves manually typed ISO separators, including year-less MM-DD', () => {
    expect(autoFormatBirthdayInputWithFormat('04-', '04', 'iso')).toBe('04-');
    expect(autoFormatBirthdayInputWithFormat('04-3', '04-', 'iso')).toBe('04-3');
    expect(autoFormatBirthdayInputWithFormat('04-30', '04-3', 'iso')).toBe('04-30');
    expect(autoFormatBirthdayInputWithFormat('1990-', '1990', 'iso')).toBe('1990-');
    expect(autoFormatBirthdayInputWithFormat('1990-04-', '1990-04', 'iso')).toBe('1990-04-');
  });

  test('strips a trailing ISO separator after deleting a digit', () => {
    expect(autoFormatBirthdayInputWithFormat('1990-', '1990-0', 'iso')).toBe('1990');
  });
});
