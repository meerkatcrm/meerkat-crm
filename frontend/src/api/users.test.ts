import { describe, test, expect, vi, beforeEach, afterEach } from 'vitest';
import { getDefaultCountry, setSelfContact, updateDefaultCountry } from './users';

const fetchMock = vi.fn();

describe('setSelfContact', () => {
  beforeEach(() => {
    fetchMock.mockReset();
    fetchMock.mockImplementation(() => Promise.resolve(new Response('{}', { status: 200 })));
    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  test('marks a contact with a PUT naming it', async () => {
    await expect(setSelfContact(7)).resolves.toBe(7);

    const [url, init] = fetchMock.mock.calls[0];
    expect(String(url)).toMatch(/\/users\/self-contact$/);
    expect(init?.method).toBe('PUT');
    expect(JSON.parse(String(init?.body))).toEqual({ contact_id: 7 });
  });

  test('clears the mark with a DELETE, never with an empty PUT', async () => {
    await expect(setSelfContact(null)).resolves.toBeNull();

    const [url, init] = fetchMock.mock.calls[0];
    expect(String(url)).toMatch(/\/users\/self-contact$/);
    expect(init?.method).toBe('DELETE');
  });
});

describe('default country', () => {
  beforeEach(() => {
    fetchMock.mockReset();
    fetchMock.mockImplementation(() =>
      Promise.resolve(new Response('{"default_country":null,"countries":["FR"]}', { status: 200 }))
    );
    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  test('reads the setting', async () => {
    await expect(getDefaultCountry()).resolves.toEqual({ default_country: null, countries: ['FR'] });
    expect(String(fetchMock.mock.calls[0][0])).toMatch(/\/users\/default-country$/);
  });

  test('saves with a PATCH, the empty string meaning none', async () => {
    await updateDefaultCountry('');

    const [url, init] = fetchMock.mock.calls[0];
    expect(String(url)).toMatch(/\/users\/default-country$/);
    expect(init?.method).toBe('PATCH');
    expect(JSON.parse(String(init?.body))).toEqual({ default_country: '' });
  });
});
