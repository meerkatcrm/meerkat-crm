import { format } from 'date-fns';
import { apiJson } from './client';
import { now } from '../utils/now';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];
export type EmploymentHistoryEntry = Schemas['EmploymentHistory'];
export type EmploymentHistoryFormData = Schemas['EmploymentHistoryBody'];
export type EmploymentHistoryResponse = Schemas['EmploymentHistoryList'];
type EmploymentHistorySaved = Schemas['EmploymentHistorySaved'];

export async function getEmploymentHistory(
  contactId: number | string
): Promise<EmploymentHistoryResponse> {
  return apiJson(`/contacts/${contactId}/employment-history`);
}

export async function createEmploymentHistory(
  contactId: number | string,
  data: EmploymentHistoryFormData
): Promise<EmploymentHistorySaved> {
  return apiJson(`/contacts/${contactId}/employment-history`, { method: 'POST', body: JSON.stringify(data) });
}

export async function updateEmploymentHistory(
  contactId: number | string,
  entryId: number,
  data: EmploymentHistoryFormData
): Promise<EmploymentHistorySaved> {
  return apiJson(`/contacts/${contactId}/employment-history/${entryId}`, { method: 'PUT', body: JSON.stringify(data) });
}

export async function deleteEmploymentHistory(
  contactId: number | string,
  entryId: number
): Promise<void> {
  await apiJson(`/contacts/${contactId}/employment-history/${entryId}`, { method: 'DELETE' });
}

export async function endEmploymentHistory(
  contactId: number | string,
  entryId: number
): Promise<EmploymentHistorySaved> {
  // The user's local today, which can differ from the server's UTC date.
  const today = format(now(), 'yyyy-MM-dd');
  return apiJson(`/contacts/${contactId}/employment-history/${entryId}/end?date=${today}`, { method: 'POST' });
}
