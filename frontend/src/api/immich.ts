// Calls for the Immich integration: the connection to the user's Immich server and
// the Immich person a contact is linked to, and its photos. The types come from the backend's
// OpenAPI document.
import { apiFetch, apiJson, API_BASE_URL, parseErrorResponse } from './client';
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

export type ImmichPhoto = Schemas['ImmichPhoto'];
export type ImmichPhotos = Schemas['ImmichPhotos'];

/** Which photos to list: of days (YYYY-MM-DD), of the Immich person a contact is linked to, or the latest. */
export interface ImmichPhotoQuery {
  from?: string;
  to?: string;
  contactId?: number;
}

export async function getImmichPhotos(query: ImmichPhotoQuery, page = 1): Promise<ImmichPhotos> {
  const params = new URLSearchParams({ page: String(page) });
  if (query.from) params.set('from', query.from);
  if (query.to) params.set('to', query.to);
  if (query.contactId) params.set('contact_id', String(query.contactId));
  return apiJson(`/immich/photos?${params}`);
}

// A photo scaled down, for an <img>, as immichThumbnailUrl.
export function immichPhotoUrl(assetId: string, size: 'thumbnail' | 'preview' = 'thumbnail'): string {
  return `${API_BASE_URL}/immich/photo?asset_id=${encodeURIComponent(assetId)}&size=${size}`;
}

/** Downloads a photo as a file, to attach it like one picked from disk. */
export async function fetchImmichPhoto(photo: ImmichPhoto): Promise<File> {
  const response = await apiFetch(immichPhotoUrl(photo.id, 'preview'), { timeout: 60000 });
  if (!response.ok) throw await parseErrorResponse(response);
  return new File([await response.blob()], photo.file_name || 'immich.jpg', { type: 'image/jpeg' });
}
