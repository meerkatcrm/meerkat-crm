import { describe, expect, it, vi } from 'vitest';
import { endDateToSend } from './activityDates';

vi.mock('./today', () => ({ todayISO: () => '2026-07-10' }));

describe('endDateToSend', () => {
  it('sends a later day as the end date', () => {
    expect(endDateToSend('2026-07-10', '2026-07-14')).toBe('2026-07-14T00:00:00.000Z');
  });

  it('sends no end date for an empty field or the first day', () => {
    expect(endDateToSend('2026-07-10', '')).toBeNull();
    expect(endDateToSend('2026-07-10', '2026-07-10')).toBeNull();
  });

  it('refuses an unreadable end date and one before the first day', () => {
    expect(endDateToSend('2026-07-10', null)).toBeUndefined();
    expect(endDateToSend('2026-07-10', '2026-07-09')).toBeUndefined();
  });

  it('measures against today when the date is empty', () => {
    expect(endDateToSend('', '2026-07-12')).toBe('2026-07-12T00:00:00.000Z');
    expect(endDateToSend('', '2026-07-09')).toBeUndefined();
  });
});
