// The images of notes, activities and contacts
import { API_BASE_URL, ApiError, apiJson } from './client';
import type { components } from '../types/generated/api';

type Schemas = components['schemas'];

export type ImageOwnerType = 'notes' | 'activities' | 'contacts';

/** How many images a note or an activity takes; the server refuses more. */
export const MAX_ITEM_IMAGES = 20;
/** How many images a contact takes. */
export const MAX_CONTACT_IMAGES = 50;

/** An image in an edit form: the id of a saved one, or a file still to be uploaded. */
export type StagedImage = number | File;

// For a plain <img src>: the browser authenticates only with the httpOnly
// auth_token cookie (getAuthHeaders sends no Authorization header), so the
// image request is authenticated like any apiFetch call.
export function imageUrl(id: number, size: 'thumbnail' | 'full' = 'full'): string {
  return `${API_BASE_URL}/images/${id}${size === 'thumbnail' ? '?thumbnail=true' : ''}`;
}

const MAX_SIDE = 1600;

/**
 * Re-encodes the image in the browser so phone photos arrive upright (the
 * browser applies the EXIF orientation; the server's JPEG decoder does not)
 * and small. Falls back to the original file when the browser cannot decode
 * it (HEIC outside Safari): the server converts those, and its HEIC decoder
 * applies the HEIC rotation itself (TestItemImage_HEICRotationIsApplied).
 */
async function prepareImage(file: File): Promise<Blob> {
  try {
    const bitmap = await createImageBitmap(file);
    const scale = Math.min(1, MAX_SIDE / Math.max(bitmap.width, bitmap.height));
    const canvas = document.createElement('canvas');
    canvas.width = Math.round(bitmap.width * scale);
    canvas.height = Math.round(bitmap.height * scale);
    const ctx = canvas.getContext('2d')!;
    // JPEG has no alpha: transparent areas would turn black.
    ctx.fillStyle = '#fff';
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
    bitmap.close();
    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.85));
    return blob ?? file;
  } catch {
    return file;
  }
}

export async function uploadImage(type: ImageOwnerType, ownerId: number, file: File): Promise<Schemas['ImageAdded']> {
  const formData = new FormData();
  formData.append('image', await prepareImage(file), 'image.jpg');
  return apiJson(`/${type}/${ownerId}/images`, { method: 'POST', body: formData, timeout: 60000 });
}

/** Deletes an image; one that is gone already is no error. */
export async function deleteImage(id: number): Promise<void> {
  try {
    await apiJson(`/images/${id}`, { method: 'DELETE' });
  } catch (err) {
    if (!(err instanceof ApiError && err.status === 404)) throw err;
  }
}

async function orderImages(type: ImageOwnerType, ownerId: number, ids: number[]): Promise<void> {
  await apiJson(`/${type}/${ownerId}/images`, { method: 'PUT', body: JSON.stringify({ image_ids: ids }) });
}

const UPLOADS_AT_ONCE = 2;

// What has been uploaded, so that saving again after an error does not add it twice.
const uploaded = new WeakMap<File, { owner: string; id: number }>();

const sameOrder = (a: number[], b: number[]) => a.length === b.length && a.every((id, i) => id === b[i]);

/**
 * Makes `images` the images of a saved note, activity or contact, which had `before`. An image
 * that cannot be uploaded does not keep the others from being saved; the first error
 * is thrown at the end.
 */
export async function saveImages(
  type: ImageOwnerType,
  ownerId: number,
  images: StagedImage[],
  before: number[] = []
): Promise<void> {
  const owner = `${type}/${ownerId}`;
  const removed = before.filter((id) => !images.includes(id));
  for (const id of removed) await deleteImage(id);

  let stored = before.filter((id) => !removed.includes(id));
  const errors: unknown[] = [];
  const queue = images.filter((image) => image instanceof File).filter((file) => uploaded.get(file)?.owner !== owner);
  const upload = async () => {
    for (let file = queue.shift(); file; file = queue.shift()) {
      try {
        const added = await uploadImage(type, ownerId, file);
        uploaded.set(file, { owner, id: added.id });
        // The answers may come out of turn; the longest list is the latest.
        if (added.image_ids.length > stored.length) stored = added.image_ids;
      } catch (err) {
        errors.push(err);
      }
    }
  };
  await Promise.all(Array.from({ length: UPLOADS_AT_ONCE }, upload));

  const wanted = images
    .map((image) => (image instanceof File ? uploaded.get(image) : { owner, id: image }))
    .filter((image) => image?.owner === owner)
    .map((image) => image!.id);
  if (!sameOrder(wanted, stored)) await orderImages(type, ownerId, wanted);
  if (errors.length > 0) throw errors[0];
}

export type ContactImages = Schemas['ContactImages'];
/** The square part of an image to use, in fractions of the image's size. */
export type ImageCrop = Schemas['ImageCrop'];

export async function getContactImages(contactId: string | number): Promise<ContactImages> {
  return apiJson(`/contacts/${contactId}/images`);
}

/** Makes one of the contact's images its profile picture; returns the changed contact. */
export async function setProfileImage(contactId: string | number, imageId: number, crop: ImageCrop): Promise<Schemas['Contact']> {
  return apiJson(`/contacts/${contactId}/profile_image`, {
    method: 'PUT',
    body: JSON.stringify({ image_id: imageId, crop }),
  });
}

/** The contact has no room for another image. */
export class ContactImagesFullError extends Error {}

/**
 * Adds a picture to the contact's images and makes it the profile picture. Throws a
 * ContactImagesFullError when it does not fit.
 */
export async function uploadProfileImage(contactId: number, file: File, crop: ImageCrop): Promise<Schemas['Contact']> {
  const owner = `contacts/${contactId}`;
  let image = uploaded.get(file);
  if (image?.owner !== owner) {
    try {
      image = { owner, id: (await uploadImage('contacts', contactId, file)).id };
    } catch (err) {
      // The server answers 400 to a file it cannot read as well.
      const refused = err instanceof ApiError && err.status === 400;
      // When this fails too, the refusal is still what the user needs to know.
      const images = refused ? await getContactImages(contactId).catch(() => null) : null;
      if (images && images.image_ids.length >= MAX_CONTACT_IMAGES) throw new ContactImagesFullError();
      throw err;
    }
    uploaded.set(file, image);
  }
  return setProfileImage(contactId, image.id, crop);
}
