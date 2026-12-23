import { describe, test, expect, vi, beforeEach, afterEach } from 'vitest';
import { getCurrentUser } from './admin';
import { apiJson } from './client';

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

describe('getCurrentUser', () => {
  const fetchMock = vi.fn();

  beforeEach(async () => {
    vi.stubGlobal('fetch', fetchMock);
    // A write drops whatever an earlier test left behind.
    fetchMock.mockResolvedValueOnce(json({}));
    await apiJson('/logout', { method: 'POST' });
    fetchMock.mockReset();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  test('asks the server once for several callers', async () => {
    fetchMock.mockResolvedValueOnce(json({ id: 1, username: 'mira' }));

    const [first, second] = await Promise.all([getCurrentUser(), getCurrentUser()]);
    const third = await getCurrentUser();

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(first.username).toBe('mira');
    expect(second).toBe(first);
    expect(third).toBe(first);
    expect(Object.isFrozen(first)).toBe(true);
  });

  test('asks again after a write', async () => {
    fetchMock
      .mockResolvedValueOnce(json({ id: 1, self_contact_id: null }))
      .mockResolvedValueOnce(json({}))
      .mockResolvedValueOnce(json({ id: 1, self_contact_id: 7 }));

    expect((await getCurrentUser()).self_contact_id).toBeNull();
    await apiJson('/users/self-contact', { method: 'PUT', body: '{}' });

    expect((await getCurrentUser()).self_contact_id).toBe(7);
  });

  test.each([
    ['the tab is shown again', () => document.dispatchEvent(new Event('visibilitychange'))],
    ['the window gets the focus', () => window.dispatchEvent(new Event('focus'))],
  ])('asks again when %s', async (_name, comeBack) => {
    fetchMock
      .mockResolvedValueOnce(json({ id: 1, mcp_enabled: false }))
      .mockResolvedValueOnce(json({ id: 1, mcp_enabled: true }));

    expect((await getCurrentUser()).mcp_enabled).toBe(false);
    comeBack();

    expect((await getCurrentUser()).mcp_enabled).toBe(true);
  });

  test('does not keep a failed request', async () => {
    fetchMock
      .mockResolvedValueOnce(json({ error: { code: 'INTERNAL', message: 'boom' } }, 500))
      .mockResolvedValueOnce(json({ id: 1, username: 'mira' }));

    await expect(getCurrentUser()).rejects.toThrow('boom');

    expect((await getCurrentUser()).username).toBe('mira');
  });
});
