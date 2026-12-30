// Circle-related API calls. The types come from the backend's OpenAPI document.
// A circle is named in the body or the query, never the path: its name is free text.
import { apiJson } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];
export type Circle = Schemas['Circle'];
export type CircleBody = Schemas['CircleBody'];
export type CircleUpdateBody = Schemas['CircleUpdateBody'];

// Every circle with its colour, description and number of contacts, empty ones included.
export async function getCircleDetails(): Promise<Circle[]> {
  const list = await apiJson<Schemas['CircleList']>('/circles');
  return list.circles;
}

// Creates a circle that no contact is in yet.
export async function createCircle(data: CircleBody): Promise<Circle> {
  return apiJson('/circles', { method: 'POST', body: JSON.stringify(data) });
}

// Replaces a circle's colour and description; new_name renames it on every contact.
export async function updateCircle(data: CircleUpdateBody): Promise<Circle> {
  return apiJson('/circles', { method: 'PUT', body: JSON.stringify(data) });
}

// Deletes a circle and takes its contacts out of it. The contacts are kept.
export async function deleteCircle(name: string): Promise<void> {
  await apiJson(`/circles?${new URLSearchParams({ name }).toString()}`, { method: 'DELETE' });
}
