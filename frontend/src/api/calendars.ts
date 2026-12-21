import { apiJson } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];

export type CalendarSubscription = Schemas['CalendarSubscription'];

export type CalendarSubscriptionInput = Schemas['CalendarSubscriptionBody'];

export type CalendarSyncResult = Schemas['CalendarSynced'];

export async function getCalendarSubscriptions(): Promise<CalendarSubscription[]> {
  const data = await apiJson<Schemas['CalendarSubscriptionList'] | undefined>('/calendars', {
    errorMessage: 'Unable to load calendar subscriptions.',
  });
  return data?.calendars || [];
}

export async function createCalendarSubscription(
  input: CalendarSubscriptionInput
): Promise<CalendarSubscription> {
  return apiJson<CalendarSubscription>('/calendars', {
    method: 'POST',
    body: JSON.stringify(input),
    errorMessage: 'Unable to add calendar.',
  });
}

export async function updateCalendarSubscription(
  id: number,
  input: CalendarSubscriptionInput
): Promise<CalendarSubscription> {
  return apiJson<CalendarSubscription>(`/calendars/${id}`, {
    method: 'PUT',
    body: JSON.stringify(input),
    errorMessage: 'Unable to update calendar.',
  });
}

export async function deleteCalendarSubscription(id: number): Promise<void> {
  await apiJson(`/calendars/${id}`, {
      method: 'DELETE',
      errorMessage: 'Unable to delete calendar.',
    });
  }

  export async function syncCalendarSubscription(id: number): Promise<CalendarSyncResult> {
    return apiJson<CalendarSyncResult>(`/calendars/${id}/sync`, {
      method: 'POST',
      timeout: 120000,
      errorMessage: 'Unable to sync calendar.',
    });
  }
