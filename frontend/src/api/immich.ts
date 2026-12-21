// Calls for the Immich integration: the connection to the user's Immich server and
// the Immich person a contact is linked to. The types come from the backend's
// OpenAPI document.
import { apiJson, API_BASE_URL } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];
export type ImmichConnection = Schemas['ImmichConnection'];
export type ImmichPerson = Schemas['ImmichPerson'];
type ApiContact = Schemas['Contact'];

export async function getImmichConnection(): Promise<ImmichConnection> {
  return apiJson('/immich/connection');
}

export async function saveImmichConnection(body: Schemas['ImmichConnectionBody']): Promise<ImmichConnection> {
  return apiJson('/immich/connection', { method: 'PUT', body: JSON.stringify(body) });
}

export async function deleteImmichConnection(): Promise<void> {
  await apiJson('/immich/connection', { method: 'DELETE' });
}

// Starts a sync and returns at once; poll getImmichConnection for the outcome.
export async function startImmichSync(): Promise<void> {
  await apiJson('/immich/sync', { method: 'POST' });
}

export async function getImmichPeople(): Promise<ImmichPerson[]> {
  return (await apiJson<Schemas['ImmichPeople']>('/immich/people')).people;
}

// The face picture, for an <img>: the session cookie authenticates the request.
export function immichThumbnailUrl(personId: string): string {
  return `${API_BASE_URL}/immich/thumbnail?person_id=${encodeURIComponent(personId)}`;
}

export async function linkImmichPerson(contactId: number, personId: string, usePhoto = false): Promise<ApiContact> {
  return apiJson(`/contacts/${contactId}/immich-person`, {
    method: 'PUT',
    body: JSON.stringify({ person_id: personId, use_photo: usePhoto }),
  });
}

export async function unlinkImmichPerson(contactId: number): Promise<ApiContact> {
  return apiJson(`/contacts/${contactId}/immich-person`, { method: 'DELETE' });
}
