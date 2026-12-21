import { apiJson, ApiError } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];

/** `sync_running` is true while a sync started via startCardDAVSync is still running. */
export type CardDAVConnection = Schemas['CardDAVConnection'];

export type CardDAVDirection = CardDAVConnection['direction'];

export type CardDAVConnectionInput = Schemas['CardDAVConnectionBody'];

export type DiscoveredAddressBook = Schemas['DiscoveredAddressBook'];

/** Counts from the last completed run. */
export type ContactSyncStats = NonNullable<Schemas['ContactSyncStats']>;

// Returns null when no connection is configured yet (404).
export async function getCardDAVConnection(): Promise<CardDAVConnection | null> {
  try {
    return await apiJson<CardDAVConnection>('/carddav/connection', {
      errorMessage: 'Unable to load the CardDAV connection.',
    });
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) {
      return null;
    }
    throw err;
  }
}

export async function saveCardDAVConnection(
  input: CardDAVConnectionInput
): Promise<CardDAVConnection> {
  return apiJson<CardDAVConnection>('/carddav/connection', {
    method: 'PUT',
    body: JSON.stringify(input),
    errorMessage: 'Unable to save the CardDAV connection.',
  });
}

export async function deleteCardDAVConnection(): Promise<void> {
  await apiJson('/carddav/connection', {
      method: 'DELETE',
      errorMessage: 'Unable to disconnect the CardDAV server.',
    });
  }

  export async function discoverCardDAVAddressBooks(input: Schemas['CardDAVDiscoverBody']): Promise<DiscoveredAddressBook[]> {
    const data = await apiJson<Schemas['CardDAVAddressBooks'] | undefined>('/carddav/discover', {
      method: 'POST',
      body: JSON.stringify(input),
      timeout: 60000,
      errorMessage: 'Unable to discover address books.',
    });
    return data?.address_books || [];
  }

  /**
   * Starts a sync on the server and returns as soon as it has been accepted (202).
   * A first sync can run for minutes, so the outcome is not awaited here — poll
   * getCardDAVConnection and watch `sync_running`, then read `last_sync_status`
   * and `last_sync_stats`.
   */
  export async function startCardDAVSync(): Promise<void> {
    await apiJson('/carddav/connection/sync', {
      method: 'POST',
      errorMessage: 'Unable to start the contact sync.',
    });
  }
