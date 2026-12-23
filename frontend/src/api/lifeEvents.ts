// Life events of a contact. The types come from the backend's OpenAPI document.
import { apiJson } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];
export type LifeEvent = Schemas['LifeEvent'];
export type LifeEventFormData = Schemas['LifeEventBody'];

// The types the dialog offers. They are stored in English, like relationship types,
// and shown translated; any other text is a type of the user's own.
export const LIFE_EVENT_TYPES = [
  'Anniversary', 'First met', 'Engagement', 'Wedding', 'Child born', 'Graduation',
  'New job', 'Moved', 'Retirement', 'Divorce',
] as const;

export function lifeEventTypeKey(type: string): string {
  return `lifeEvents.types.${type.toLowerCase().replace(/ /g, '_')}`;
}

export async function getLifeEvents(contactId: number | string): Promise<LifeEvent[]> {
  const data = await apiJson<Schemas['LifeEventList']>(`/contacts/${contactId}/life-events`);
  return data.life_events;
}

export async function createLifeEvent(contactId: number | string, data: LifeEventFormData): Promise<void> {
  await apiJson(`/contacts/${contactId}/life-events`, { method: 'POST', body: JSON.stringify(data) });
}

export async function updateLifeEvent(contactId: number | string, eventId: number, data: LifeEventFormData): Promise<void> {
  await apiJson(`/contacts/${contactId}/life-events/${eventId}`, { method: 'PUT', body: JSON.stringify(data) });
}

export async function deleteLifeEvent(contactId: number | string, eventId: number): Promise<void> {
  await apiJson(`/contacts/${contactId}/life-events/${eventId}`, { method: 'DELETE' });
}
