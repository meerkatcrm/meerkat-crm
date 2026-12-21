// Contact-related API calls. The contact types come from the backend's OpenAPI document.
import { apiFetch, apiJson, API_BASE_URL, getAuthHeaders, parseErrorResponse } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];
type ApiContact = Schemas['Contact'];

// The server returns every part of a value; only a request may leave some out.
export type ContactValue = Required<Schemas['ContactEmail']>;
export type ContactAddress = Required<Schemas['ContactAddress']>;

type Identity = 'ID' | 'firstname' | 'lastname';
type ValueLists = 'emails' | 'phones' | 'urls' | 'impps' | 'addresses';
type Associations = 'relationships' | 'activities' | 'notes' | 'reminders' | 'employment_histories';

// A contact as the app holds it. Most are loaded with ?fields= or sit half-filled in
// a form, so only the identity is certain; the rest takes its names and types from the API.
export type Contact = Pick<ApiContact, Identity> &
  Partial<Omit<ApiContact, Identity | ValueLists | Associations | 'CreatedAt' | 'UpdatedAt'>> & {
    emails?: ContactValue[];
    phones?: ContactValue[];
    urls?: ContactValue[];
    impps?: ContactValue[];
    addresses?: ContactAddress[];
  };

export type Birthday = Schemas['Birthday'];
export type ContactsResponse = Omit<Schemas['ContactPage'], 'contacts'> & { contacts: Contact[] };

export interface GetContactsParams {
  page?: number;
  limit?: number;
  search?: string;
  circle?: string;
  sort?: string;
  order?: string;
  includeArchived?: boolean;
  archived?: boolean;
}

// Get all contacts with pagination and filters
export async function getContacts(
  params: GetContactsParams
): Promise<ContactsResponse> {
  const { page = 1, limit = 25, search = '', circle = '', sort, order, includeArchived, archived } = params;

  const queryParams = new URLSearchParams({
    page: page.toString(),
    limit: limit.toString(),
  });

  if (search) queryParams.append('search', search);
  if (circle) queryParams.append('circle', circle);
  if (sort) queryParams.append('sort', sort);
  if (order) queryParams.append('order', order);
  if (includeArchived) queryParams.append('include_archived', 'true');
  if (archived !== undefined) queryParams.append('archived', archived.toString());

  queryParams.append('fields', 'ID,firstname,lastname,nickname,circles,photo_thumbnail,archived,organization,email');

  return apiJson(`/contacts?${queryParams.toString()}`);
}

// Every contact of a circle (archived ones excluded, like the list). The backend
// caps a page at 100 contacts, so this walks the pages.
export async function getCircleContacts(circle: string): Promise<Contact[]> {
  const contacts: Contact[] = [];
  for (let page = 1; ; page++) {
    const response = await getContacts({ circle, page, limit: 100 });
    const batch = response.contacts || [];
    contacts.push(...batch);
    if (batch.length === 0 || contacts.length >= response.total) return contacts;
  }
}

// Get single contact
export async function getContact(
  id: string | number,
  fields?: string[]
): Promise<Contact> {
  const query = fields && fields.length > 0 ? `?fields=${fields.join(',')}` : '';
  return apiJson(`/contacts/${id}${query}`);
}

// Create contact
export async function createContact(
  data: Partial<Contact>
): Promise<Contact> {
  const result = await apiJson<{ contact: Contact }>('/contacts', {
    method: 'POST',
    body: JSON.stringify(data),
  });
  return result.contact;
}

// Update contact.
// Callers pass the whole contact, so the employment fields are removed here: the UI
// changes them only through the employment history endpoints, and a stale copy in
// another tab must not overwrite a newer job.
export async function updateContact(
  id: string | number,
  data: Partial<Contact>
): Promise<Contact> {
  const { organization, department, job_title, role, ...payload } = data;
  return apiJson(`/contacts/${id}`, {
    method: 'PUT',
    body: JSON.stringify(payload),
  });
}

// Delete contact
export async function deleteContact(
  id: string | number
): Promise<void> {
  await apiJson(`/contacts/${id}`, {
    method: 'DELETE',
  });
}

// Get contact profile picture
export async function getContactProfilePicture(
  id: string | number,
  thumbnail: boolean = false
): Promise<Blob | null> {
  const url = thumbnail
    ? `${API_BASE_URL}/contacts/${id}/profile_picture?thumbnail=true`
    : `${API_BASE_URL}/contacts/${id}/profile_picture`;
  const response = await apiFetch(url);

  if (!response.ok) {
    return null;
  }

  return response.blob();
}

// Upload contact profile picture
export async function uploadProfilePicture(
  id: string | number,
  imageBlob: Blob
): Promise<void> {
  const formData = new FormData();
  formData.append('photo', imageBlob, 'profile.jpg');

  await apiJson(`/contacts/${id}/profile_picture`, {
    method: 'POST',
    body: formData,
  });
}

// Remove contact profile picture
export async function removeProfilePicture(id: string | number): Promise<void> {
  await apiJson(`/contacts/${id}/profile_picture`, {
    method: 'DELETE',
  });
}

// Get all circles
export async function getCircles(): Promise<string[]> {
  return apiJson<string[]>('/contacts/circles');
}

// Get random contacts (returns 5 contacts)
export async function getRandomContacts(): Promise<Contact[]> {
  const data = await apiJson<{ contacts: Contact[] }>('/contacts/random');
  return data.contacts;
}

// Get upcoming birthdays (returns up to 10 birthdays for contacts and relationships)
export async function getUpcomingBirthdays(): Promise<Birthday[]> {
  const data = await apiJson<Schemas['UpcomingBirthdays']>('/contacts/birthdays');
  return data.birthdays;
}

// Archive a contact (deletes all reminders)
export async function archiveContact(
  id: string | number
): Promise<Contact> {
  return apiJson(`/contacts/${id}/archive`, {
    method: 'POST',
  });
}

// Unarchive a contact
export async function unarchiveContact(
  id: string | number
): Promise<Contact> {
  return apiJson(`/contacts/${id}/unarchive`, {
    method: 'POST',
  });
}

export type DuplicateReason = 'name' | 'email' | 'phone';

export interface DuplicateContactSummary {
  ID: number;
  firstname: string;
  lastname: string;
  nickname: string;
  email: string;
  phone: string;
  organization: string;
  photo_thumbnail: string;
  archived: boolean;
}

export interface DuplicatePair {
  contacts: [DuplicateContactSummary, DuplicateContactSummary];
  reasons: DuplicateReason[];
}

// A field both contacts fill with different values. `field` is the contact's
// JSON field name, "photo", or "custom_fields.<name>".
export interface MergeConflict {
  field: string;
  target_value: string;
  source_value: string;
}

export interface MergePreview {
  target: Contact;
  source: Contact;
  conflicts: MergeConflict[];
  moved: {
    notes: number;
    activities: number;
    reminders: number;
    relationships: number;
    employment_histories: number;
  };
}

export type MergeResolution = 'target' | 'source';

// List pairs of contacts that probably describe the same person
export async function getDuplicateContacts(): Promise<DuplicatePair[]> {
  const response = await apiFetch(
    `${API_BASE_URL}/contacts/duplicates`,
    { headers: getAuthHeaders() }
  );

  if (!response.ok) {
    throw await parseErrorResponse(response);
  }

  const result = await response.json();
  return result.duplicates || [];
}

// Mark two contacts as not duplicates of each other
export async function dismissDuplicate(
  contactAId: number,
  contactBId: number
): Promise<void> {
  await apiJson('/contacts/duplicates/dismiss', {
    method: 'POST',
    body: JSON.stringify({ contact_a_id: contactAId, contact_b_id: contactBId }),
  });
}

// Preview merging the source contact into the target
export async function getMergePreview(
  targetId: string | number,
  sourceId: string | number
): Promise<MergePreview> {
  return apiJson(`/contacts/${targetId}/merge-preview?source_id=${encodeURIComponent(sourceId)}`);
}

// Merge the source contact into the target; the source is deleted
export async function mergeContacts(
  targetId: string | number,
  sourceId: number,
  resolutions: Record<string, MergeResolution>
): Promise<Contact> {
  return apiJson(`/contacts/${targetId}/merge`, {
    method: 'POST',
    body: JSON.stringify({ source_id: sourceId, resolutions }),
  });
}

// Fields bulk edit can set. City goes to each contact's primary address.
export type BulkContactField =
  | 'how_we_met'
  | 'food_preference'
  | 'work_information'
  | 'organization'
  | 'department'
  | 'job_title'
  | 'role'
  | 'city';

export type BulkUpdateContactsInput = {
  contact_ids: number[];
  add_circles?: string[];
  remove_circles?: string[];
  archived?: boolean;
} & Partial<Record<BulkContactField, string>>;

// Applies one change to many contacts at once; all of them or none are changed.
export async function bulkUpdateContacts(
  input: BulkUpdateContactsInput
): Promise<{ updated: number }> {
  return apiJson('/contacts/bulk-update', {
    method: 'POST',
    body: JSON.stringify(input),
  });
}
