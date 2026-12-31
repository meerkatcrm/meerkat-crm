// Activities-related API calls
import { apiJson } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];

export type ActivityContact = Schemas['ActivityContact'];

export type Activity = Schemas['Activity'];

export type ActivitiesResponse = Schemas['ActivityPage'];

export interface GetActivitiesParams {
  page?: number;
  limit?: number;
  includeContacts?: boolean;
  search?: string;
  fromDate?: string;
  toDate?: string;
}

// Get all activities
export async function getActivities(
  params: GetActivitiesParams
): Promise<ActivitiesResponse> {
  const { page = 1, limit = 25, includeContacts = false } = params;
  const search = params.search?.trim();

  const queryParams = new URLSearchParams({
    page: page.toString(),
    limit: limit.toString(),
  });

  if (includeContacts) {
    queryParams.append('include', 'contacts');
  }

  if (search) {
    queryParams.append('search', search);
  }

  if (params.fromDate) {
    queryParams.append('fromDate', params.fromDate);
  }

  if (params.toDate) {
    queryParams.append('toDate', params.toDate);
  }

  return apiJson(`/activities?${queryParams.toString()}`);
}

// Get activities for a contact
export async function getContactActivities(
  contactId: string | number
): Promise<Schemas['ActivityList']> {
  return apiJson(`/contacts/${contactId}/activities`);
}

// Add a contact to existing activities, keeping those who already took part
export async function addContactToActivities(
  contactId: string | number,
  activityIds: number[]
): Promise<void> {
  await apiJson(`/contacts/${contactId}/activities`, {
    method: 'POST',
    body: JSON.stringify({ activity_ids: activityIds }),
  });
}

// Get single activity
export async function getActivity(
  id: string | number
): Promise<Activity> {
  return apiJson(`/activities/${id}`);
}

// Create activity
export async function createActivity(
  data: {
    title: string;
    description: string;
    location: string;
    date: string;
    end_date?: string | null;
    contact_ids: number[];
  }
): Promise<Activity> {
  const res = await apiJson<Schemas['ActivitySaved']>('/activities', {
    method: 'POST',
    body: JSON.stringify(data),
  });
  return res.activity;
}

// Update activity
export async function updateActivity(
  id: string | number,
  data: Schemas['ActivityBody']
): Promise<Activity> {
  return apiJson(`/activities/${id}`, {
    method: 'PUT',
    body: JSON.stringify(data),
  });
}

// Delete activity
export async function deleteActivity(
  id: string | number
): Promise<void> {
  await apiJson(`/activities/${id}`, {
    method: 'DELETE',
  });
}
