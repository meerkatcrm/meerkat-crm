import { test, expect, vi, beforeEach } from 'vitest';
import * as client from './client';
import { ContactImagesFullError, saveImages, uploadProfileImage } from './images';

vi.mock('./client', async (original) => ({ ...(await original<typeof client>()), apiJson: vi.fn() }));
const apiJson = vi.mocked(client.apiJson);

// A server that keeps the images of one note.
let stored: number[];
let refuse: string[];
let nextId: number;
const calls = () => apiJson.mock.calls.map(([path, init]) => `${init?.method} ${path}`);

beforeEach(() => {
  vi.clearAllMocks();
  stored = [1, 2, 3];
  refuse = [];
  nextId = 10;
  apiJson.mockImplementation(async (path, init) => {
    if (init?.method === 'POST') {
      const text = await ((init.body as FormData).get('image') as File).text();
      if (refuse.includes(text)) throw new Error(`refused ${text}`);
      stored = [...stored, nextId];
      return { id: nextId++, image_ids: stored } as never;
    }
    if (init?.method === 'DELETE') stored = stored.filter((id) => !path.endsWith(`/${id}`));
    if (init?.method === 'PUT') stored = JSON.parse(init.body as string).image_ids;
    return {} as never;
  });
});

const file = (name: string) => new File([name], name, { type: 'image/jpeg' });

test('unchanged images need no request', async () => {
  await saveImages('notes', 7, [1, 2, 3], [1, 2, 3]);
  expect(apiJson).not.toHaveBeenCalled();
});

test('removed images go, new ones are uploaded and the order is set', async () => {
  await saveImages('notes', 7, [3, file('a'), 1], [1, 2, 3]);
  expect(calls()).toEqual(['DELETE /images/2', 'POST /notes/7/images', 'PUT /notes/7/images']);
  expect(stored).toEqual([3, 10, 1]);
});

test('images added at the end need no order', async () => {
  await saveImages('notes', 7, [1, 2, 3, file('a')], [1, 2, 3]);
  expect(calls()).toEqual(['POST /notes/7/images']);
});

test('one refused image does not hold back the others, and saving again adds nothing twice', async () => {
  const [a, b, c] = [file('a'), file('b'), file('c')];
  refuse = ['b'];
  await expect(saveImages('notes', 7, [a, b, c, 1], [1, 2, 3])).rejects.toThrow('refused b');
  expect(stored).toEqual([10, 11, 1]);

  refuse = [];
  await saveImages('notes', 7, [a, b, c, 1], [1, 2, 3]);
  expect(stored).toEqual([10, 12, 11, 1]);
});

test('an image that is gone already does not fail the save', async () => {
  apiJson.mockRejectedValueOnce(new client.ApiError('gone', 'NOT_FOUND', 404));
  await saveImages('notes', 7, [1, 2], [1, 2, 3]);
});

test.each([
  { count: 50, full: true },
  { count: 49, full: false },
])('a refused profile picture with $count photos: full = $full', async ({ count, full }) => {
  const refusal = new client.ApiError('refused', 'VALIDATION_ERROR', 400);
  apiJson.mockImplementation(async (_, init) => {
    if (init?.method === 'POST') throw refusal;
    return { image_ids: Array.from({ length: count }, (_, i) => i + 1), profile_image_id: null, shared: [] } as never;
  });
  const err = await uploadProfileImage(7, file('a'), { x: 0, y: 0, width: 1 }).catch((e) => e);
  if (full) expect(err).toBeInstanceOf(ContactImagesFullError);
  else expect(err).toBe(refusal);
});

test('a refused profile picture is reported as such when the photos cannot be counted', async () => {
  const refusal = new client.ApiError('refused', 'VALIDATION_ERROR', 400);
  apiJson.mockImplementation(async (_, init) => {
    throw init?.method === 'POST' ? refusal : new TypeError('Failed to fetch');
  });
  await expect(uploadProfileImage(7, file('a'), { x: 0, y: 0, width: 1 })).rejects.toBe(refusal);
});
