import { describe, test, expect, vi, beforeEach, afterEach } from 'vitest';
import { getCircleContacts, getContactProfilePicture, getContacts, updateContact, type Contact } from './contacts';

const fetchMock = vi.fn();

describe('updateContact', () => {
  beforeEach(() => {
    fetchMock.mockReset();
    fetchMock.mockResolvedValue(new Response(JSON.stringify({ ID: 1 }), { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  test('does not send the employment fields, so a stale copy cannot overwrite a newer job', async () => {
    const stale: Partial<Contact> = {
      firstname: 'Erin',
      nickname: 'E',
      organization: 'Acme',
      department: 'R&D',
      job_title: 'Engineer',
      role: 'Lead',
    };

    await updateContact(1, stale);

    const [url, init] = fetchMock.mock.calls[0];
    expect(String(url)).toMatch(/\/contacts\/1$/);
    expect(init?.method).toBe('PUT');
    expect(JSON.parse(String(init?.body))).toEqual({ firstname: 'Erin', nickname: 'E' });
  });
});

describe('getContacts', () => {
  beforeEach(() => {
    fetchMock.mockReset();
    fetchMock.mockImplementation(async () => new Response(JSON.stringify({ contacts: [], total: 0 }), { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  const query = () => new URL(String(fetchMock.mock.calls[0][0]), 'http://x').searchParams;

  test('sends one circle parameter per circle, the match mode and the row fields', async () => {
    await getContacts({ circles: ['Work', 'A, B'], circleMatch: 'all' });

    expect(query().getAll('circle')).toEqual(['Work', 'A, B']);
    expect(query().get('circle_match')).toBe('all');
    expect(query().get('fields')?.split(',')).toEqual(expect.arrayContaining(['phones', 'emails', 'updated_at']));
  });

  test('sends neither circle parameter without circles', async () => {
    await getContacts({ circles: [] });

    expect(query().has('circle')).toBe(false);
    expect(query().has('circle_match')).toBe(false);
  });

  test('leaves out an empty circle', async () => {
    await getContacts({ circles: ['', 'Work'] });

    expect(query().getAll('circle')).toEqual(['Work']);
  });
});

describe('getCircleContacts', () => {
  const page = (count: number, total: number) =>
    new Response(JSON.stringify({ contacts: Array.from({ length: count }, (_, i) => ({ ID: i })), total }), { status: 200 });

  beforeEach(() => {
    fetchMock.mockReset();
    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  test('walks the pages until it has every contact of the circle', async () => {
    fetchMock.mockResolvedValueOnce(page(100, 120)).mockResolvedValueOnce(page(20, 120));

    expect(await getCircleContacts('Crowd')).toHaveLength(120);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(String(fetchMock.mock.calls[1][0])).toContain('page=2');
    expect(String(fetchMock.mock.calls[1][0])).toContain('circle=Crowd');
  });

  test('stops at an empty page when the total promises more than the server returns', async () => {
    fetchMock.mockResolvedValueOnce(page(100, 250)).mockImplementation(async () => page(0, 250));

    expect(await getCircleContacts('Crowd')).toHaveLength(100);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });
});

describe('getContactProfilePicture', () => {
  beforeEach(() => {
    fetchMock.mockReset();
    fetchMock.mockResolvedValue(new Response('picture', { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  test('asks the server each time: the URL does not change with the picture', async () => {
    await getContactProfilePicture(7);

    const [url, init] = fetchMock.mock.calls[0];
    expect(String(url)).toMatch(/\/contacts\/7\/profile_picture$/);
    expect(init?.cache).toBe('no-cache');
  });
});
