import { todayISO } from './today';

/**
 * The end_date to send for an activity. Both arguments are what parseDateInput returned
 * for the two date fields. null means no end date (an end on the first day is none);
 * undefined means the typed end date cannot be saved: unreadable, or before the first day.
 */
export function endDateToSend(date: string | null, endDate: string | null): string | null | undefined {
  if (endDate === null) return undefined;
  const firstDay = date || todayISO(); // an activity saved without a date is saved as today
  if (!endDate || endDate === firstDay) return null;
  return endDate > firstDay ? new Date(endDate).toISOString() : undefined;
}
