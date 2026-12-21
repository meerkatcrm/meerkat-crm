import { apiJson } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];

export type Webhook = Schemas['Webhook'];

export type WebhookCreateResponse = Schemas['WebhookCreated'];

export type WebhookDelivery = Schemas['WebhookDelivery'];

/** The form's values. The API takes only the event names in its spec. */
interface WebhookInput {
  name: string;
  url: string;
  events: string[];
  is_active: boolean;
}

export async function getWebhooks(): Promise<Webhook[]> {
  const data = await apiJson<{ webhooks?: Webhook[] } | undefined>('/webhooks', {
    errorMessage: 'Unable to load webhooks.',
  });
  return data?.webhooks || [];
}

export async function createWebhook(input: WebhookInput): Promise<WebhookCreateResponse> {
  return apiJson<WebhookCreateResponse>('/webhooks', {
    method: 'POST',
    body: JSON.stringify(input),
    errorMessage: 'Unable to create webhook.',
  });
}

export async function updateWebhook(
  id: number,
  input: WebhookInput
): Promise<Webhook> {
  return apiJson<Webhook>(`/webhooks/${id}`, {
    method: 'PUT',
    body: JSON.stringify(input),
    errorMessage: 'Unable to update webhook.',
  });
}

export async function deleteWebhook(id: number): Promise<void> {
  await apiJson(`/webhooks/${id}`, {
      method: 'DELETE',
      errorMessage: 'Unable to delete webhook.',
    });
  }

  export async function testWebhook(id: number): Promise<{ delivery: WebhookDelivery }> {
    return apiJson<{ delivery: WebhookDelivery }>(`/webhooks/${id}/test`, {
      method: 'POST',
      errorMessage: 'Unable to test webhook.',
    });
  }

  export async function getWebhookDeliveries(id: number): Promise<WebhookDelivery[]> {
    const data = await apiJson<{ deliveries?: WebhookDelivery[] } | undefined>(`/webhooks/${id}/deliveries`, {
      errorMessage: 'Unable to load deliveries.',
    });
    return data?.deliveries || [];
  }
