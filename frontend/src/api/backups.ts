// Calls for the server's backups (administrators only).
// The types come from the backend's OpenAPI document.
import { API_BASE_URL, apiJson } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];
export type Backup = Schemas['Backup'];
export type Backups = Schemas['Backups'];

export async function getBackups(): Promise<Backups> {
  return apiJson('/admin/backups');
}

// Makes a backup now. It copies the database and every photo, so it gets more time.
export async function createBackup(): Promise<Backup> {
  return apiJson('/admin/backups', { method: 'POST', timeout: 5 * 60 * 1000 });
}

export async function deleteBackup(id: number): Promise<void> {
  await apiJson(`/admin/backups/${id}`, { method: 'DELETE' });
}

// The address of a backup's file, for a link: the browser downloads it itself,
// so a large backup is never held in memory.
export function backupDownloadUrl(id: number): string {
  return `${API_BASE_URL}/admin/backups/${id}/download`;
}
