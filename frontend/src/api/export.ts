// Export API functions
import { API_BASE_URL, apiFetch, getAuthHeaders, parseErrorResponse } from './client';

/**
 * The file name a Content-Disposition header gives: filename* (the name as written, with
 * accents and other scripts) before the ASCII filename.
 */
export function filenameFromDisposition(header: string | null, defaultFilename: string): string {
  if (!header) return defaultFilename;
  const encoded = /filename\*=UTF-8''([^;]+)/i.exec(header)?.[1];
  if (encoded) {
    try {
      return decodeURIComponent(encoded.trim());
    } catch {
      // badly encoded: fall through to the plain name
    }
  }
  const plain = /filename=([^;]+)/.exec(header)?.[1];
  return plain ? plain.replace(/"/g, '').trim() : defaultFilename;
}

/**
 * Helper function to download a file from an API response
 */
async function downloadFileFromResponse(response: Response, defaultFilename: string): Promise<void> {
  const filename = filenameFromDisposition(response.headers.get('Content-Disposition'), defaultFilename);

  // Get the blob data
  const blob = await response.blob();

  // Create a download link and trigger download
  const url = window.URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  window.URL.revokeObjectURL(url);
}

/**
 * Export all user data as CSV
 * Downloads a CSV file containing all contacts, activities, notes, relationships, and reminders
 */
export async function exportDataAsCsv(): Promise<void> {
  const response = await apiFetch(`${API_BASE_URL}/export`, {
    method: 'GET',
    headers: getAuthHeaders(),
  });

  if (!response.ok) {
    const error = await parseErrorResponse(response);
    throw error;
  }

  await downloadFileFromResponse(response, 'meerkat-export.csv');
}

/**
 * Export all contacts as VCF (vCard)
 * Downloads a VCF file containing all contacts with their photos
 */
export async function exportContactsAsVcf(): Promise<void> {
  const response = await apiFetch(`${API_BASE_URL}/export/vcf`, {
    method: 'GET',
    headers: getAuthHeaders(),
  });

  if (!response.ok) {
    const error = await parseErrorResponse(response);
    throw error;
  }

  await downloadFileFromResponse(response, 'meerkat-contacts.vcf');
}

/**
 * Export a single contact as VCF (vCard)
 * Downloads a VCF file for the given contact
 */
export async function exportContactAsVcf(contactId: number | string): Promise<void> {
  const response = await apiFetch(`${API_BASE_URL}/contacts/${contactId}/vcf`, {
    method: 'GET',
    headers: getAuthHeaders(),
  });

  if (!response.ok) {
    const error = await parseErrorResponse(response);
    throw error;
  }

  await downloadFileFromResponse(response, `contact-${contactId}.vcf`);
}
