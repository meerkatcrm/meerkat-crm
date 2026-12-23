import { apiJson } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];
export type Gift = Schemas['Gift'];
export type GiftBody = Schemas['GiftBody'];
export type GiftStatus = Gift['status'];

export const GIFT_STATUSES: GiftStatus[] = ['idea', 'given', 'received'];

export async function getContactGifts(contactId: number | string): Promise<Gift[]> {
  const res = await apiJson<Schemas['GiftList']>(`/contacts/${contactId}/gifts`);
  return res.gifts;
}

export async function createGift(data: GiftBody): Promise<Gift> {
  return apiJson('/gifts', { method: 'POST', body: JSON.stringify(data) });
}

export async function updateGift(id: number, data: GiftBody): Promise<Gift> {
  return apiJson(`/gifts/${id}`, { method: 'PUT', body: JSON.stringify(data) });
}

export async function deleteGift(id: number): Promise<void> {
  await apiJson(`/gifts/${id}`, { method: 'DELETE' });
}

/** The body that saves a gift as it is, for a change to one of its fields. */
export function giftBody(gift: Gift): GiftBody {
  return {
    title: gift.title,
    description: gift.description,
    url: gift.url,
    status: gift.status,
    date: gift.date,
    contact_ids: gift.contacts.map((c) => c.ID),
  };
}
