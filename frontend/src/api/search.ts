// The global search. The types come from the backend's OpenAPI document.
import { apiJson } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];
export type SearchResults = Schemas['SearchResults'];
export type SearchSegment = Schemas['SearchSegment'];
export type SearchGroupName = 'contacts' | 'notes' | 'activities' | 'gifts';

export const SEARCH_GROUPS: SearchGroupName[] = ['contacts', 'notes', 'activities', 'gifts'];

export interface SearchParams {
  /** Only this group; without it every group answers with its first `limit` results. */
  type?: SearchGroupName;
  limit?: number;
  page?: number;
}

export async function search(query: string, { type, limit, page }: SearchParams = {}): Promise<SearchResults> {
  const params = new URLSearchParams({ q: query });
  if (type) params.set('type', type);
  if (limit) params.set('limit', String(limit));
  if (page) params.set('page', String(page));
  return apiJson(`/search?${params.toString()}`);
}
