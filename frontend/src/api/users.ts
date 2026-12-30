// User settings and preferences API calls
import { apiJson } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];

export async function updateLanguage(language: string): Promise<string> {
  const data = await apiJson<Schemas['LanguageSaved'] | undefined>('/users/language', {
    method: 'PATCH',
    body: JSON.stringify({ language }),
    errorMessage: 'Unable to update language.',
  });
  return data?.message || 'Language updated successfully.';
}

export async function updateDateFormat(dateFormat: string): Promise<string> {
  const data = await apiJson<Schemas['DateFormatSaved'] | undefined>('/users/date-format', {
    method: 'PATCH',
    body: JSON.stringify({ date_format: dateFormat }),
    errorMessage: 'Unable to update date format.',
  });
  return data?.message || 'Date format updated successfully.';
}

export async function getCustomFieldNames(): Promise<string[]> {
  const data = await apiJson<Schemas['CustomFieldNames'] | undefined>('/users/custom-fields', {
    errorMessage: 'Unable to get custom field names.',
  });
  return data?.custom_field_names || [];
}

export async function updateCustomFieldNames(names: string[]): Promise<string[]> {
  const data = await apiJson<Schemas['CustomFieldNamesSaved'] | undefined>('/users/custom-fields', {
    method: 'PATCH',
    body: JSON.stringify({ names }),
    errorMessage: 'Unable to update custom field names.',
  });
  return data?.custom_field_names || names;
}

export type CircleFilter = Schemas['CircleFilter'];

export type CircleFilterMode = CircleFilter['mode'];

// carddav: which circles Meerkat's built-in CardDAV server shows the user's devices.
// birthday: which circles' contacts appear in upcoming birthdays.
export type CircleFilterName = 'carddav' | 'birthday';

export async function getCircleFilter(name: CircleFilterName): Promise<CircleFilter> {
  const data = await apiJson<CircleFilter | undefined>(`/users/${name}-circle-filter`, {
    errorMessage: 'Unable to get the circle filter.',
  });
  return { mode: data?.mode ?? 'all', circles: data?.circles ?? [] };
}

export async function updateCircleFilter(name: CircleFilterName, filter: CircleFilter): Promise<CircleFilter> {
  const data = await apiJson<CircleFilter | undefined>(`/users/${name}-circle-filter`, {
    method: 'PATCH',
    body: JSON.stringify(filter),
    errorMessage: 'Unable to update the circle filter.',
  });
  return { mode: data?.mode ?? filter.mode, circles: data?.circles ?? filter.circles };
}

export async function updateEnabledContactFields(fields: string[]): Promise<string[]> {
  const data = await apiJson<Schemas['EnabledContactFieldsSaved'] | undefined>('/users/enabled-contact-fields', {
    method: 'PATCH',
    body: JSON.stringify({ fields }),
    errorMessage: 'Unable to update enabled contact fields.',
  });
  return data?.enabled_contact_fields || fields;
}

/**
 * Marks a contact as the user themself ("me"), or clears the mark with null.
 * At most one contact is "me": marking another one moves the mark.
 */
export async function setSelfContact(contactId: number | null): Promise<number | null> {
  if (contactId === null) {
    await apiJson('/users/self-contact', { method: 'DELETE', errorMessage: 'Unable to update which contact is you.' });
    return null;
  }
  await apiJson('/users/self-contact', {
    method: 'PUT',
    body: JSON.stringify({ contact_id: contactId }),
    errorMessage: 'Unable to update which contact is you.',
  });
  return contactId;
}

export async function updateContactFieldDisplay(hideEmpty: boolean): Promise<boolean> {
  const data = await apiJson<Schemas['ContactFieldDisplaySaved'] | undefined>('/users/contact-field-display', {
    method: 'PATCH',
    body: JSON.stringify({ hide_empty_contact_fields: hideEmpty }),
    errorMessage: 'Unable to update contact field display.',
  });
  return data?.hide_empty_contact_fields ?? hideEmpty;
}

export async function updateHiddenContactTabs(tabs: string[]): Promise<string[]> {
  const data = await apiJson<Schemas['HiddenContactTabs'] | undefined>('/users/hidden-contact-tabs', {
    method: 'PATCH',
    body: JSON.stringify({ tabs }),
    errorMessage: 'Unable to update the contact tabs.',
  });
  return data?.hidden_contact_tabs ?? tabs;
}

export async function updateMcpEnabled(enabled: boolean): Promise<boolean> {
  const data = await apiJson<Schemas['MCPSaved'] | undefined>('/users/mcp', {
    method: 'PATCH',
    body: JSON.stringify({ mcp_enabled: enabled }),
    errorMessage: 'Unable to update the MCP server setting.',
  });
  return data?.mcp_enabled ?? enabled;
}

export async function updateCardDavHideDeceased(hide: boolean): Promise<boolean> {
  const data = await apiJson<Schemas['CardDAVDeceasedSaved'] | undefined>('/users/carddav-deceased', {
    method: 'PATCH',
    body: JSON.stringify({ hide_deceased: hide }),
    errorMessage: 'Unable to update the phone sync setting.',
  });
  return data?.hide_deceased ?? hide;
}

export async function getDefaultCountry(): Promise<Schemas['DefaultCountrySettings']> {
  return apiJson<Schemas['DefaultCountrySettings']>('/users/default-country', {
    errorMessage: 'Unable to get the default country.',
  });
}

// '' means none. The server saves before converting contacts, so after an error
// the same value can be sent again.
export async function updateDefaultCountry(country: string): Promise<void> {
  await apiJson('/users/default-country', {
    method: 'PATCH',
    body: JSON.stringify({ default_country: country }),
    errorMessage: 'Unable to update the default country.',
  });
}
