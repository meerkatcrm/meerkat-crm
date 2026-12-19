// Calls for the trash: deleted contacts that can still be restored.
// The types come from the backend's OpenAPI document.
import { apiJson } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];
export type Trash = Schemas['Trash'];
export type TrashedContact = Schemas['TrashedContact'];

export async function getTrash(): Promise<Trash> {
  return apiJson('/trash/contacts');
}

export async function restoreTrashedContact(id: number): Promise<void> {
  await apiJson(`/trash/contacts/${id}/restore`, { method: 'POST' });
}

// Delete one contact in the trash for good
export async function purgeTrashedContact(id: number): Promise<void> {
  await apiJson(`/trash/contacts/${id}`, { method: 'DELETE' });
}

// Delete every contact in the trash for good; returns how many
export async function emptyTrash(): Promise<number> {
  const result = await apiJson<Schemas['TrashEmptied']>('/trash/contacts', { method: 'DELETE' });
  return result.purged;
}
