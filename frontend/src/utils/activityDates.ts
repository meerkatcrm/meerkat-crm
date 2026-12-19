import { now } from './now';

/**
 * The end_date to send for an activity. Both arguments are what parseDateInput returned
 * for the two date fields. null means no end date (an end on the first day is none);
 * undefined means the typed end date cannot be saved: unreadable, or before the first day.
 */
export function endDateToSend(date: string | null, endDate: string | null): string | null | undefined {
  if (endDate === null) return undefined;
  // An activity saved without a date gets now().toISOString(): measure against that day.
  const firstDay = date || now().toISOString().slice(0, 10);
  if (!endDate || endDate === firstDay) return null;
  return endDate > firstDay ? new Date(endDate).toISOString() : undefined;
}
