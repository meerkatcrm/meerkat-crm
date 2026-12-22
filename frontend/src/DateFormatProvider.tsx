import { ReactNode, createContext, useContext, useEffect, useMemo, useState, useCallback } from "react";
import { now } from './utils/now';

export type DateFormat = "eu" | "us" | "iso";

interface DateFormatContextValue {
  dateFormat: DateFormat;
  setDateFormat: (format: DateFormat) => void;
  formatDate: (dateString: string) => string;
  formatDateRange: (start: string, end?: string | null) => string;
  formatInstantDate: (dateString: string) => string;
  formatDateTime: (dateString: string) => string;
  formatBirthday: (birthday: string, includeAge?: boolean) => string;
  formatBirthdayForInput: (birthday: string) => string;
  parseBirthdayInput: (input: string) => string | null;
  autoFormatBirthdayInput: (newValue: string, prevValue: string) => string;
  parseDateInput: (input: string) => string | null;
  parsePartialDateInput: (input: string) => string | null;
  autoFormatDateInput: (newValue: string, prevValue: string) => string;
  getBirthdayPlaceholder: () => string;
  getDatePlaceholder: () => string;
  getDateFnsFormat: () => string;
  calculateAge: (birthday: string) => number | null;
}

const DateFormatContext = createContext<DateFormatContextValue | undefined>(undefined);

const DATE_FORMAT_STORAGE_KEY = "dateFormat";

// Mounted providers, so a format arriving from the backend reaches them directly:
// they read localStorage only once, when they mount.
const backendFormatListeners = new Set<(format: DateFormat) => void>();

// Initialize date format from backend value (called on login)
export function initializeDateFormatFromBackend(dateFormat: string | undefined): void {
  if (typeof window === "undefined") {
    return;
  }
  const supportedDateFormats: DateFormat[] = ["eu", "us", "iso"];
  if (dateFormat && supportedDateFormats.includes(dateFormat as DateFormat)) {
    window.localStorage.setItem(DATE_FORMAT_STORAGE_KEY, dateFormat as DateFormat);
    backendFormatListeners.forEach((listener) => listener(dateFormat as DateFormat));
  }
}

const getStoredFormat = (): DateFormat => {
  if (typeof window === "undefined") {
    return "eu";
  }

  const storedValue = window.localStorage.getItem(DATE_FORMAT_STORAGE_KEY);
  const supportedDateFormats: DateFormat[] = ["eu", "us", "iso"];
  if (storedValue && supportedDateFormats.includes(storedValue as DateFormat)) {
    return storedValue as DateFormat;
  }

  return "eu";
};

/**
 * Shared age-in-years math between two full dates. birthday must be
 * YYYY-MM-DD (year-unknown "--MM-DD" is rejected by callers before this
 * is reached). Returns null if age would be negative.
 */
function ageBetween(birthday: string, atDate: Date): number | null {
  const parts = birthday.split('-');
  if (parts.length !== 3 || parts[0].length !== 4) {
    return null;
  }

  const birthYear = parseInt(parts[0], 10);
  const month = parseInt(parts[1], 10);
  const day = parseInt(parts[2], 10);

  if (isNaN(day) || isNaN(month) || isNaN(birthYear)) {
    return null;
  }

  const atYear = atDate.getFullYear();
  const atMonth = atDate.getMonth() + 1;
  const atDay = atDate.getDate();

  let age = atYear - birthYear;
  if (month > atMonth || (month === atMonth && day > atDay)) {
    age--;
  }

  return age >= 0 ? age : null;
}

/**
 * Calculate age from a birthday string (YYYY-MM-DD or --MM-DD) as of today.
 * Returns null if no year is provided or if the format is invalid.
 */
export function calculateAgeFromBirthday(birthday: string): number | null {
  if (!birthday || birthday.startsWith('--')) {
    return null;
  }
  return ageBetween(birthday, now());
}

/**
 * Calculate age at a specific full date (e.g. age at death). Both
 * birthday and atDateString must be full YYYY-MM-DD dates; returns null
 * if either is missing, year-unknown, or malformed.
 */
export function calculateAgeAtDate(birthday: string, atDateString: string): number | null {
  if (!birthday || birthday.startsWith('--')) {
    return null;
  }
  if (!atDateString) {
    return null;
  }

  const atParts = atDateString.split('-');
  if (atParts.length !== 3 || atParts[0].length !== 4) {
    return null;
  }

  const atYear = parseInt(atParts[0], 10);
  const atMonth = parseInt(atParts[1], 10);
  const atDay = parseInt(atParts[2], 10);
  if (isNaN(atYear) || isNaN(atMonth) || isNaN(atDay)) {
    return null;
  }

  const atDate = new Date(atYear, atMonth - 1, atDay);
  if (isNaN(atDate.getTime())) {
    return null;
  }

  return ageBetween(birthday, atDate);
}

/**
 * Format a standard date (ISO format) to the user's preferred display format
 */
/**
 * Map the user's date-format preference to the equivalent date-fns format
 * string, for components (e.g. MUI's DatePicker) that render/parse dates
 * via a date-fns format string rather than these helpers directly.
 */
export function dateFnsFormatFor(format: DateFormat): string {
  switch (format) {
    case 'eu':
      return 'dd.MM.yyyy';
    case 'iso':
      return 'yyyy-MM-dd';
    default: // us
      return 'MM/dd/yyyy';
  }
}

export function formatDateWithFormat(dateString: string, format: DateFormat): string {
  if (!dateString) return '';

  // Partial dates (YYYY, YYYY-MM) keep their precision instead of becoming day 01.
  const partial = /^(\d{4})-(\d{2})$/.exec(dateString);
  if (partial) {
    return dateFnsFormatFor(format)
      .replace(/d+[./-]?|[./-]?d+/, '')
      .replace('MM', partial[2])
      .replace('yyyy', partial[1]);
  }
  if (/^\d{4}$/.test(dateString)) return dateString;

  const date = new Date(dateString);
  if (isNaN(date.getTime())) return dateString;
  
  const day = String(date.getUTCDate()).padStart(2, '0');
  const month = String(date.getUTCMonth() + 1).padStart(2, '0');
  const year = date.getUTCFullYear();
  
  switch (format) {
    case 'eu':
      return `${day}.${month}.${year}`;
    case 'iso':
      return `${year}-${month}-${day}`;
    default: // us
      return `${month}/${day}/${year}`;
  }
}

const pad = (value: number) => String(value).padStart(2, '0');

/**
 * Format a date range, leaving out the month and year that start and end share (EU and US styles).
 * Without an end, or with an end on the start day, it is a single date.
 */
export function formatDateRangeWithFormat(start: string, end: string | null | undefined, format: DateFormat): string {
  const from = new Date(start);
  const to = end ? new Date(end) : null;
  if (!end || !to || isNaN(from.getTime()) || isNaN(to.getTime())) return formatDateWithFormat(start, format);

  const [y1, m1, d1] = [from.getUTCFullYear(), from.getUTCMonth(), from.getUTCDate()];
  const [y2, m2, d2] = [to.getUTCFullYear(), to.getUTCMonth(), to.getUTCDate()];
  if (y1 === y2 && m1 === m2 && d1 === d2) return formatDateWithFormat(start, format);
  if (format === 'iso' || y1 !== y2) return `${formatDateWithFormat(start, format)} – ${formatDateWithFormat(end, format)}`;

  const two = (n: number) => String(n).padStart(2, '0');
  const [day1, day2, month1, month2] = [two(d1), two(d2), two(m1 + 1), two(m2 + 1)];
  if (format === 'eu') {
    return m1 === m2 ? `${day1}.–${day2}.${month1}.${y1}` : `${day1}.${month1}.–${day2}.${month2}.${y1}`;
  }
  return m1 === m2 ? `${month1}/${day1}–${day2}/${y1}` : `${month1}/${day1}–${month2}/${day2}/${y1}`;
}

/**
 * Format a real instant (e.g. a created-at timestamp) as the calendar day it falls on
 * where the user is. formatDateWithFormat reads the UTC day, which is right for
 * date-only values stored as midnight UTC but off by one for instants near midnight.
 */
export function formatInstantDateWithFormat(dateString: string, format: DateFormat): string {
  if (!dateString) return '';

  const date = new Date(dateString);
  if (isNaN(date.getTime())) return dateString;

  const localDay = `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
  return formatDateWithFormat(localDay, format);
}

/**
 * Format a timestamp to the user's preferred date format plus the local 24-hour time
 */
export function formatDateTimeWithFormat(dateString: string, format: DateFormat): string {
  if (!dateString) return '';

  const date = new Date(dateString);
  if (isNaN(date.getTime())) return dateString;

  return `${formatInstantDateWithFormat(dateString, format)} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/**
 * Format a birthday (YYYY-MM-DD or --MM-DD) to the user's preferred display format
 * Optionally includes age calculation
 */
export function formatBirthdayWithFormat(birthday: string, format: DateFormat, includeAge: boolean = false): string {
  if (!birthday) return '';
  
  // Check if it's a year-less birthday (starts with --)
  if (birthday.startsWith('--')) {
    // --MM-DD format
    const month = birthday.substring(2, 4);
    const day = birthday.substring(5, 7);
    
    switch (format) {
      case 'eu':
        return `${day}.${month}.`;
      case 'iso':
        return `${month}-${day}`;
      default: // us
        return `${month}/${day}`;
    }    
  }

  // YYYY-MM-DD format
  const parts = birthday.split('-');
  if (parts.length === 3) {
    const year = parts[0];
    const month = parts[1];
    const day = parts[2];
    
    let dateStr: string;

    switch (format) {
      case 'eu':
        dateStr = `${day}.${month}.${year}`; break;
      case 'iso':
        dateStr = `${year}-${month}-${day}`; break;
      default: // us
        dateStr = `${month}/${day}/${year}`;
    }

    // Calculate age if requested and year is valid
    if (includeAge && year && year.length === 4) {
      const birthYear = parseInt(year, 10);
      if (!isNaN(birthYear)) {
        const today = now();
        const birthDate = new Date(birthYear, parseInt(month, 10) - 1, parseInt(day, 10));
        let age = today.getFullYear() - birthYear;
        
        // Adjust if birthday hasn't occurred yet this year
        if (today < new Date(today.getFullYear(), birthDate.getMonth(), birthDate.getDate())) {
          age--;
        }
        
        if (age >= 0) {
          return `${dateStr} (${age})`;
        }
      }
    }
    
    return dateStr;
  }

  return birthday; // Return as-is if format doesn't match
}

/**
 * Format a birthday for editing (convert ISO to display format)
 */
export function formatBirthdayForInputWithFormat(birthday: string, format: DateFormat): string {
  if (!birthday) return '';
  
  // Check if it's a year-less birthday (starts with --)
  if (birthday.startsWith('--')) {
    const month = birthday.substring(2, 4);
    const day = birthday.substring(5, 7);
    
    switch (format) {
      case 'eu':
        return `${day}.${month}.`;
      case 'iso':
        return `${month}-${day}`;
      default:
        return `${month}/${day}`;
    }    
  }

  // YYYY-MM-DD format
  const parts = birthday.split('-');
  if (parts.length === 3) {
    const year = parts[0];
    const month = parts[1];
    const day = parts[2];
    
    switch (format) {
      case "eu":
        return `${day}.${month}.${year}`;
      case "iso":
        return `${year}-${month}-${day}`;
      default:
        return `${month}/${day}/${year}`;
    }    
  }

  return birthday;
}

/**
 * Parse user input in display format back to ISO format for storage
 * Returns null if input is invalid: unreadable, or on a day that does not exist (30.02.,
 * or 29.02. of a year without one). A date in the future is fine: an expected date of birth.
 */
export function parseBirthdayInputWithFormat(input: string, format: DateFormat): string | null {
  const iso = readBirthdayInput(input, format);
  if (!iso) return iso;
  // 2000 is a leap year, so it has every day a birthday without a year can be on.
  const [year, month, day] = (iso.startsWith('--') ? '2000-' + iso.slice(2) : iso).split('-');
  return isCalendarDate(year, month, day) ? iso : null;
}

function readBirthdayInput(input: string, format: DateFormat): string | null {
  if (!input || input.trim() === '') return '';
  
  const trimmed = input.trim();
  
  // Also accept ISO format directly (YYYY-MM-DD or --MM-DD)
  const isoFullDateRegex = /^\d{4}-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])$/;
  const isoYearlessRegex = /^--(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])$/;
  if (isoFullDateRegex.test(trimmed) || isoYearlessRegex.test(trimmed)) {
    return trimmed;
  }
  
  if (format === "eu") {
    // EU format: DD.MM.YYYY or DD.MM.
    // Full date with year
    const euFullMatch = trimmed.match(/^(\d{1,2})\.(\d{1,2})\.(\d{4})$/);
    if (euFullMatch) {
      const day = euFullMatch[1].padStart(2, '0');
      const month = euFullMatch[2].padStart(2, '0');
      const year = euFullMatch[3];
      
      // Validate date components
      const dayNum = parseInt(day, 10);
      const monthNum = parseInt(month, 10);
      if (monthNum < 1 || monthNum > 12 || dayNum < 1 || dayNum > 31) {
        return null;
      }
      
      return `${year}-${month}-${day}`;
    }
    
    // Year-less format: DD.MM. or DD.MM
    const euYearlessMatch = trimmed.match(/^(\d{1,2})\.(\d{1,2})\.?$/);
    if (euYearlessMatch) {
      const day = euYearlessMatch[1].padStart(2, '0');
      const month = euYearlessMatch[2].padStart(2, '0');
      
      // Validate date components
      const dayNum = parseInt(day, 10);
      const monthNum = parseInt(month, 10);
      if (monthNum < 1 || monthNum > 12 || dayNum < 1 || dayNum > 31) {
        return null;
      }
      
      return `--${month}-${day}`;
    }
  } else {
    // US format: MM/DD/YYYY or MM/DD
    // Full date with year
    const usFullMatch = trimmed.match(/^(\d{1,2})\/(\d{1,2})\/(\d{4})$/);
    if (usFullMatch) {
      const month = usFullMatch[1].padStart(2, '0');
      const day = usFullMatch[2].padStart(2, '0');
      const year = usFullMatch[3];
      
      // Validate date components
      const dayNum = parseInt(day, 10);
      const monthNum = parseInt(month, 10);
      if (monthNum < 1 || monthNum > 12 || dayNum < 1 || dayNum > 31) {
        return null;
      }
      
      return `${year}-${month}-${day}`;
    }
    
    // Year-less format: us MM/DD or iso MM-DD
    const usYearlessMatch = trimmed.match(/^(\d{1,2})[-/](\d{1,2})$/);
    if (usYearlessMatch) {
      const month = usYearlessMatch[1].padStart(2, '0');
      const day = usYearlessMatch[2].padStart(2, '0');
      
      // Validate date components
      const dayNum = parseInt(day, 10);
      const monthNum = parseInt(month, 10);
      if (monthNum < 1 || monthNum > 12 || dayNum < 1 || dayNum > 31) {
        return null;
      }
      
      return `--${month}-${day}`;
    }
  }
  
  return null;
}

/**
 * Parse user input in display format back to ISO format for storage.
 * Unlike parseBirthdayInputWithFormat, the year is always required.
 * Returns null if input is invalid
 */
// Rejects days the month does not have, which new Date() would silently roll into the next month.
function isCalendarDate(year: string, month: string, day: string): boolean {
  const date = new Date(Date.UTC(parseInt(year, 10), parseInt(month, 10) - 1, parseInt(day, 10)));
  return date.getUTCMonth() === parseInt(month, 10) - 1 && date.getUTCDate() === parseInt(day, 10);
}

export function parseDateInputWithFormat(input: string, format: DateFormat): string | null {
  if (!input || input.trim() === '') return '';

  const trimmed = input.trim();

  const isoDateRegex = /^(\d{4})-(\d{1,2})-(\d{1,2})$/;
  const isoMatch = trimmed.match(isoDateRegex);
  if (isoMatch) {
    const year = isoMatch[1];
    const month = isoMatch[2].padStart(2, '0');
    const day = isoMatch[3].padStart(2, '0');
    if (!isCalendarDate(year, month, day)) {
      return null;
    }
    return `${year}-${month}-${day}`;
  }

  if (format === 'eu') {
    const euMatch = trimmed.match(/^(\d{1,2})\.(\d{1,2})\.(\d{4})$/);
    if (euMatch) {
      const day = euMatch[1].padStart(2, '0');
      const month = euMatch[2].padStart(2, '0');
      const year = euMatch[3];

      if (!isCalendarDate(year, month, day)) {
        return null;
      }

      return `${year}-${month}-${day}`;
    }
  } else if (format === 'us') {
    const usMatch = trimmed.match(/^(\d{1,2})\/(\d{1,2})\/(\d{4})$/);
    if (usMatch) {
      const month = usMatch[1].padStart(2, '0');
      const day = usMatch[2].padStart(2, '0');
      const year = usMatch[3];

      if (!isCalendarDate(year, month, day)) {
        return null;
      }

      return `${year}-${month}-${day}`;
    }
  }

  return null;
}

/**
 * Parse a date that may be only a year or a month and year (e.g. the start of a job)
 * from the user's display format to YYYY, YYYY-MM or YYYY-MM-DD for storage. ISO input
 * is accepted in every format, as in parseDateInputWithFormat. Returns null if invalid.
 */
export function parsePartialDateInputWithFormat(input: string, format: DateFormat): string | null {
  if (!input || input.trim() === '') return '';

  const trimmed = input.trim();
  if (/^\d{4}$/.test(trimmed)) return trimmed;

  const iso = trimmed.match(/^(\d{4})-(\d{1,2})$/);
  const display =
    format === 'eu' ? trimmed.match(/^(\d{1,2})\.(\d{4})$/)
    : format === 'us' ? trimmed.match(/^(\d{1,2})\/(\d{4})$/)
    : null;
  const yearAndMonth = iso ? [iso[1], iso[2]] : display && [display[2], display[1]];
  if (!yearAndMonth) return parseDateInputWithFormat(trimmed, format);

  const [year, rawMonth] = yearAndMonth;
  const month = rawMonth.padStart(2, '0');
  return isCalendarDate(year, month, '01') ? `${year}-${month}` : null;
}

export function autoFormatBirthdayInputWithFormat(newValue: string, prevValue: string, format: DateFormat): string {
  // Anything but digits and separators stays as typed, so that saving reports it
  // instead of quietly saving the digits that are left, or nothing.
  if (/[^0-9./\-\s]/.test(newValue)) return newValue;

  const newDigits = newValue.replace(/[^0-9]/g, '');
  const prevDigits = prevValue.replace(/[^0-9]/g, '');

  if (format === 'iso') {
    if (newDigits.length < prevDigits.length) {
      // Digit deleted, so strip leftover trailing separator
      return newValue.replace(/-+$/, '');
    }
    // Up to four digits the input is ambiguous — a year being typed
    // (1990-04-30) or a year-less MM-DD — so leave it exactly as typed.
    if (newDigits.length <= 4) {
      return newValue;
    }
    const formatted =
      newDigits.slice(0, 4) + '-' + newDigits.slice(4, 6) +
      (newDigits.length > 6 ? '-' + newDigits.slice(6, 8) : '');
    // Preserve a separator the user just typed after YYYY-MM.
    if (
      newDigits.length === 6 &&
      newDigits.length === prevDigits.length &&
      newValue.length > prevValue.length &&
      /-$/.test(newValue)
    ) {
      return formatted + '-';
    }
    return formatted;
  }

  const sep = format === 'eu' ? '.' : '/';

  const formatDigits = (digits: string): string => {
    if (digits.length <= 2) return digits;
    if (digits.length <= 4) return digits.slice(0, 2) + sep + digits.slice(2);
    return digits.slice(0, 2) + sep + digits.slice(2, 4) + sep + digits.slice(4, 8);
  };

  if (newDigits.length < prevDigits.length) {
    // Digit deleted, so strip leftover trailing separator
    return newValue.replace(/[./]+$/, '');
  }

  if (newDigits.length === prevDigits.length) {
    const formatted = formatDigits(newDigits);
    const atBoundary = newDigits.length === 2 || newDigits.length === 4;
    const endsWithSep = /[./]$/.test(newValue);
    if (atBoundary && newValue.length > prevValue.length && endsWithSep) {
      return formatted + sep;
    }
    return formatted;
  }

  return formatDigits(newDigits);
}

export function DateFormatProvider({ children }: { children: ReactNode }) {
  const [dateFormat, setDateFormat] = useState<DateFormat>(() => getStoredFormat());

  useEffect(() => {
    if (typeof window === "undefined") {
      return;
    }

    window.localStorage.setItem(DATE_FORMAT_STORAGE_KEY, dateFormat);
  }, [dateFormat]);

  useEffect(() => {
    backendFormatListeners.add(setDateFormat);
    return () => {
      backendFormatListeners.delete(setDateFormat);
    };
  }, []);

  const formatDate = useCallback(
    (dateString: string) => formatDateWithFormat(dateString, dateFormat),
    [dateFormat]
  );

  const formatDateRange = useCallback(
    (start: string, end?: string | null) => formatDateRangeWithFormat(start, end, dateFormat),
    [dateFormat]
  );

  const formatInstantDate = useCallback(
    (dateString: string) => formatInstantDateWithFormat(dateString, dateFormat),
    [dateFormat]
  );

  const formatDateTime = useCallback(
    (dateString: string) => formatDateTimeWithFormat(dateString, dateFormat),
    [dateFormat]
  );

  const formatBirthday = useCallback(
    (birthday: string, includeAge: boolean = false) => formatBirthdayWithFormat(birthday, dateFormat, includeAge),
    [dateFormat]
  );

  const formatBirthdayForInput = useCallback(
    (birthday: string) => formatBirthdayForInputWithFormat(birthday, dateFormat),
    [dateFormat]
  );

  const parseBirthdayInput = useCallback(
    (input: string) => parseBirthdayInputWithFormat(input, dateFormat),
    [dateFormat]
  );

  const autoFormatBirthdayInput = useCallback(
    (newValue: string, prevValue: string) =>
      autoFormatBirthdayInputWithFormat(newValue, prevValue, dateFormat),
    [dateFormat]
  );

  const parseDateInput = useCallback(
    (input: string) => parseDateInputWithFormat(input, dateFormat),
    [dateFormat]
  );

  const parsePartialDateInput = useCallback(
    (input: string) => parsePartialDateInputWithFormat(input, dateFormat),
    [dateFormat]
  );

  const autoFormatDateInput = useCallback(
    (newValue: string, prevValue: string) =>
      autoFormatBirthdayInputWithFormat(newValue, prevValue, dateFormat),
    [dateFormat]
  );

  const getBirthdayPlaceholder = useCallback(() => {
    switch (dateFormat) {
      case "eu":
        return "DD.MM.YYYY";
      case "iso":
        return "YYYY-MM-DD";
      default: // us
        return "MM/DD/YYYY";
    }
  }, [dateFormat]);

  const getDatePlaceholder = useCallback(() => {
    switch (dateFormat) {
      case "eu":
        return "DD.MM.YYYY";
      case "iso":
        return "YYYY-MM-DD";
      default: // us
        return "MM/DD/YYYY";
    }
  }, [dateFormat]);

  const calculateAge = useCallback(
    (birthday: string) => calculateAgeFromBirthday(birthday),
    []
  );

  const getDateFnsFormat = useCallback(() => dateFnsFormatFor(dateFormat), [dateFormat]);

  const contextValue = useMemo(
    () => ({
      dateFormat,
      setDateFormat,
      formatDate,
      formatDateRange,
      formatInstantDate,
      formatDateTime,
      formatBirthday,
      formatBirthdayForInput,
      parseBirthdayInput,
      autoFormatBirthdayInput,
      parseDateInput,
      parsePartialDateInput,
      autoFormatDateInput,
      getBirthdayPlaceholder,
      getDatePlaceholder,
      getDateFnsFormat,
      calculateAge,
    }),
    [dateFormat, formatDate, formatDateRange, formatInstantDate, formatDateTime, formatBirthday, formatBirthdayForInput, parseBirthdayInput, autoFormatBirthdayInput, parseDateInput, parsePartialDateInput, autoFormatDateInput, getBirthdayPlaceholder, getDatePlaceholder, getDateFnsFormat, calculateAge]
  );

  return (
    <DateFormatContext.Provider value={contextValue}>
      {children}
    </DateFormatContext.Provider>
  );
}

export const useDateFormat = () => {
  const context = useContext(DateFormatContext);

  if (!context) {
    throw new Error("useDateFormat must be used within DateFormatProvider");
  }

  return context;
};
