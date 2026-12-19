import { describe, expect, it, vi } from 'vitest';
import { endDateToSend } from './activityDates';

// Half past midnight on the 11th in UTC+2: the day an empty date is saved as is still the 10th.
vi.mock('./now', () => ({ now: () => new Date('2026-07-11T00:30:00+02:00') }));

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

  it('measures against the day an empty date is saved as', () => {
    expect(endDateToSend('', '2026-07-12')).toBe('2026-07-12T00:00:00.000Z');
    expect(endDateToSend('', '2026-07-09')).toBeUndefined();
  });
});
