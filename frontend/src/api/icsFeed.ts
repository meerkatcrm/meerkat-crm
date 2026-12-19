// Calls for the calendar feed: the user's birthdays and reminders as an ICS
// subscription. The types come from the backend's OpenAPI document.
import { apiJson, API_SERVER_URL } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];
export type IcsFeed = Schemas['IcsFeed'];

export async function getIcsFeed(): Promise<IcsFeed> {
  return apiJson('/ics-feed');
}

// Creates the feed, or gives it a new URL (the old one stops working). The URL
// is returned only here.
export async function createIcsFeed(): Promise<{ feed: IcsFeed; url: string }> {
  const created = await apiJson<Schemas['IcsFeedCreated']>('/ics-feed', { method: 'POST' });
  return { feed: created.feed, url: new URL(API_SERVER_URL + created.path, window.location.origin).href };
}

export async function revokeIcsFeed(): Promise<void> {
  await apiJson('/ics-feed', { method: 'DELETE' });
}
