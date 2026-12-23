import { test, expect, vi, beforeEach } from 'vitest';
import { renderHook, act } from '@testing-library/react';
import { useGifts } from './useGifts';
import { updateGift, getContactGifts, type Gift } from '../api/gifts';

vi.mock('../api/gifts', async (original) => ({
  ...(await original<typeof import('../api/gifts')>()),
  updateGift: vi.fn(),
  getContactGifts: vi.fn(),
}));
vi.mock('../utils/today', () => ({ todayISO: () => '2026-12-23' }));

beforeEach(() => {
  vi.mocked(updateGift).mockReset().mockResolvedValue({} as Gift);
  vi.mocked(getContactGifts).mockReset().mockResolvedValue([]);
});

const idea = (date: string): Gift => ({
  ID: 1, CreatedAt: '', UpdatedAt: '', title: 'Book', description: '', url: '', status: 'idea', date,
  contacts: [{ ID: 7, firstname: 'Anna', lastname: '', nickname: '', circles: [] }],
});

test.each([
  ['', '2026-12-23'],
  ['2026-12-20', '2026-12-20'],
  ['2026-12-24', '2026-12-23'],
  ['2027-06', '2026-12-23'],
  ['2026', '2026-12-23'],
])('an idea planned for "%s" is marked as given on %s', async (planned, given) => {
  const { result } = renderHook(() => useGifts('7'));
  await act(() => result.current.handleMarkGiftGiven(idea(planned)));
  expect(updateGift).toHaveBeenCalledWith(1, expect.objectContaining({ status: 'given', date: given, contact_ids: [7] }));
});
