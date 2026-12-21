import { apiJson } from './client';
import type { components } from '../types/generated/api';
import type { RowImportAction } from './import';

type Schemas = components['schemas'];

// Per-entity totals of the connected Monica account
export type MonicaEntityCounts = Schemas['MonicaEntityCounts'];

// Response from connecting to a Monica instance
export type MonicaConnectResponse = Schemas['MonicaConnectResponse'];

// Polling payload for fetch and import progress
export type MonicaImportStatus = Schemas['MonicaImportStatus'];

// Phases of the fetch/import pipeline, reported by the status endpoint
export type MonicaPhase = MonicaImportStatus['phase'];

// Related entities that would be imported alongside one contact
export type MonicaRowRelatedCounts = Schemas['MonicaRowRelatedCounts'];

// Preview row extended with Monica-specific context
export type MonicaImportRowPreview = Omit<Schemas['MonicaImportRowPreview'], 'parsed_contact'> & {
  parsed_contact: Record<string, string>;
};

// Full preview of a fetched Monica snapshot
export type MonicaPreviewResponse = Omit<Schemas['MonicaPreviewResponse'], 'rows'> & {
  rows: MonicaImportRowPreview[];
};

// Import result extended with related-entity and photo counts. `issues` is null in
// the status until the import is done.
export type MonicaImportResult = Schemas['MonicaImportResult'];

// One Monica record that was skipped or failed, or imported without part of
// its data. reason is a code translated under settings.monicaImport.result.issues.reasons.
// count is set when several records are rolled up into this row.
export type MonicaImportIssue = Schemas['MonicaImportIssue'];

// Connect makes nine serialized requests to Monica at ~1/second, and a slow
// self-hosted instance or a single rate-limit backoff pushes that well past
// the default 30s timeout. Timing out here is worse than slow: the backend
// still completes and holds the session — with the API token — while the
// browser never learns the session id needed to use or cancel it.
const CONNECT_TIMEOUT_MS = 180000;

// Validate the Monica URL + API token and create an import session
export async function monicaConnect(
  baseUrl: string,
  apiToken: string
): Promise<MonicaConnectResponse> {
  return apiJson('/contacts/import/monica/connect', {
    method: 'POST',
    body: JSON.stringify({ base_url: baseUrl, api_token: apiToken }),
    timeout: CONNECT_TIMEOUT_MS,
  });
}

// Start the background snapshot fetch
export async function monicaStartFetch(
  sessionId: string,
  options: {
    include_relationships: boolean;
    include_extras: boolean;
    // Monica stores each relationship on both contacts. When set, only one
    // row per pair is created; the other contact shows it as incoming.
    collapse_reciprocal_relationships: boolean;
  }
): Promise<void> {
  await apiJson('/contacts/import/monica/fetch', {
    method: 'POST',
    body: JSON.stringify({ session_id: sessionId, ...options }),
  });
}

// Poll fetch/import progress
export async function monicaGetStatus(
  sessionId: string
): Promise<MonicaImportStatus> {
  return apiJson(`/contacts/import/monica/status?session_id=${encodeURIComponent(sessionId)}`);
}

// Load the contact preview once the snapshot is ready
export async function monicaGetPreview(
  sessionId: string
): Promise<MonicaPreviewResponse> {
  return apiJson(`/contacts/import/monica/preview?session_id=${encodeURIComponent(sessionId)}`);
}

// Execute the import with per-contact actions
export async function monicaConfirm(
  sessionId: string,
  actions: RowImportAction[]
): Promise<MonicaImportResult> {
  return apiJson('/contacts/import/monica/confirm', {
    method: 'POST',
    body: JSON.stringify({ session_id: sessionId, actions }),
  });
}

// Cancel a session, dropping the API token server-side
export async function monicaCancel(sessionId: string): Promise<void> {
  await apiJson(`/contacts/import/monica/session?session_id=${encodeURIComponent(sessionId)}`, {
    method: 'DELETE',
  });
}
