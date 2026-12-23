import { apiJson } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];

export type ApiToken = Schemas['ApiToken'];

export type ApiTokenCreateResponse = Schemas['ApiTokenCreated'];

export interface ApiTokensListResponse {
  tokens: ApiToken[];
}

export async function getApiTokens(): Promise<ApiTokensListResponse> {
  const data = await apiJson<{ tokens?: ApiToken[] } | undefined>('/api-tokens', {
    errorMessage: 'Unable to load API tokens.',
  });
  return { tokens: data?.tokens || [] };
}

export async function createApiToken(name: string): Promise<ApiTokenCreateResponse> {
  return apiJson<ApiTokenCreateResponse>('/api-tokens', {
    method: 'POST',
    body: JSON.stringify({ name }),
    errorMessage: 'Unable to create API token.',
  });
}

export async function revokeApiToken(id: number): Promise<void> {
  await apiJson(`/api-tokens/${id}`, {
      method: 'DELETE',
      errorMessage: 'Unable to revoke API token.',
    });
  }

/** Removes a revoked token from the list for good. The server refuses it for a token that still works. */
export async function deleteRevokedApiToken(id: number): Promise<void> {
  await apiJson(`/api-tokens/${id}?purge=true`, {
    method: 'DELETE',
    errorMessage: 'Unable to delete API token.',
  });
}
