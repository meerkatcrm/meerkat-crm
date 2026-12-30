import { test, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, cleanup, fireEvent, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { I18nextProvider } from 'react-i18next';
import i18n from './i18n/config';
import { SnackbarProvider } from './context/SnackbarContext';
import { ApiError } from './api/client';
import PhoneReviewPage from './PhoneReviewPage';
import type { PhoneReview } from './api/phoneReviews';

const api = vi.hoisted(() => ({ getPhoneReviews: vi.fn(), acceptPhoneReview: vi.fn(), rejectPhoneReview: vi.fn() }));
vi.mock('./api/phoneReviews', () => api);

const item = (over: Partial<PhoneReview> = {}): PhoneReview => ({
  contact_id: 7,
  firstname: 'Ann',
  lastname: 'Lee',
  typed: '06 12 34 56 78 (mum)',
  value: '0612345678',
  type: '',
  proposed: '+33612345678',
  proposed_type: 'mum',
  duplicate_labels: ['cell'],
  ...over,
});
const decision = { contact_id: 7, value: '0612345678', type: '', proposed: '+33612345678' };
const conflict = () => new ApiError('changed', 'CONFLICT', 409);

beforeEach(() => {
  i18n.changeLanguage('en');
  api.getPhoneReviews.mockResolvedValue([item()]);
  api.acceptPhoneReview.mockResolvedValue(undefined);
  api.rejectPhoneReview.mockResolvedValue(undefined);
});

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

const renderPage = () =>
  render(
    <I18nextProvider i18n={i18n}>
      <SnackbarProvider>
        <MemoryRouter>
          <PhoneReviewPage />
        </MemoryRouter>
      </SnackbarProvider>
    </I18nextProvider>,
  );

const button = (name: string) => screen.findByRole('button', { name });
const label = () => screen.getByRole('combobox', { name: 'Label' });
const reloaded = () => waitFor(() => expect(api.getPhoneReviews).toHaveBeenCalledTimes(2));

test('shows the numbers, the labels Accept removes, and sends the edited label', async () => {
  renderPage();
  expect(await screen.findByText(/06 12 34 56 78 \(mum\) → \+33612345678/)).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Ann Lee' })).toHaveAttribute('href', '/contacts/7');
  expect(screen.getByText(/already saved as: cell\./)).toBeInTheDocument();
  expect(label()).toHaveValue('mum');

  fireEvent.change(label(), { target: { value: 'work' } });
  fireEvent.click(await button('Accept'));
  expect(api.acceptPhoneReview).toHaveBeenCalledWith({ ...decision, duplicate_labels: ['cell'], new_type: 'work', keep_both: false });
  await reloaded();
});

test('Keep both keeps the other entries', async () => {
  renderPage();
  fireEvent.click(await button('Keep both'));
  expect(api.acceptPhoneReview).toHaveBeenCalledWith({ ...decision, duplicate_labels: ['cell'], new_type: 'mum', keep_both: true });
  await reloaded();
});

test('offers the proposed and duplicate labels, and sends a cleared one as ""', async () => {
  renderPage();
  await button('Accept');
  fireEvent.mouseDown(label());
  expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual(['mum', 'cell']);
  fireEvent.change(label(), { target: { value: '' } });
  fireEvent.click(await button('Accept'));
  expect(api.acceptPhoneReview).toHaveBeenCalledWith(expect.objectContaining({ new_type: '' }));
  await reloaded();
});

test('an unlabeled duplicate is named; without one there is no Keep both', async () => {
  api.getPhoneReviews.mockResolvedValue([item({ duplicate_labels: [''] })]);
  renderPage();
  expect(await screen.findByText(/already saved as: no label\./)).toBeInTheDocument();
  cleanup();
  api.getPhoneReviews.mockResolvedValue([item({ duplicate_labels: [] })]);
  renderPage();
  await button('Accept');
  expect(screen.queryByRole('button', { name: 'Keep both' })).not.toBeInTheDocument();
  expect(screen.queryByText(/already saved as/)).not.toBeInTheDocument();
});

test('Keep as typed rejects, and is hidden when nothing would be converted', async () => {
  renderPage();
  fireEvent.click(await button('Keep as typed'));
  expect(api.rejectPhoneReview).toHaveBeenCalledWith(decision);
  await reloaded();
  cleanup();
  api.getPhoneReviews.mockResolvedValue([item({ value: '+33612345678' })]);
  renderPage();
  await button('Accept');
  expect(screen.queryByRole('button', { name: 'Keep as typed' })).not.toBeInTheDocument();
});

test('a changed number is reloaded and the user told', async () => {
  api.acceptPhoneReview.mockRejectedValue(conflict());
  api.getPhoneReviews.mockResolvedValueOnce([item()]).mockResolvedValue([]);
  renderPage();
  fireEvent.click(await button('Accept'));
  expect(await screen.findByText(/has changed/)).toBeInTheDocument();
  expect(await screen.findByText('Nothing to review')).toBeInTheDocument();
});

test('a number no longer under review is just reloaded', async () => {
  api.rejectPhoneReview.mockRejectedValue(new ApiError('Phone review not found', 'NOT_FOUND', 404));
  api.getPhoneReviews.mockResolvedValueOnce([item()]).mockResolvedValue([]);
  renderPage();
  fireEvent.click(await button('Keep as typed'));
  expect(await screen.findByText('Nothing to review')).toBeInTheDocument();
  expect(screen.queryByText('Phone review not found')).not.toBeInTheDocument();
});

test('Accept all skips differing duplicates, sends edits, goes past 409 and reloads once', async () => {
  api.getPhoneReviews.mockResolvedValue([
    item(),
    item({ contact_id: 8, duplicate_labels: ['mum'] }),
    item({ contact_id: 9, duplicate_labels: [] }),
  ]);
  api.acceptPhoneReview.mockRejectedValueOnce(conflict()).mockResolvedValue(undefined);
  renderPage();
  await button('Accept all');
  fireEvent.change(screen.getAllByRole('combobox', { name: 'Label' })[2], { target: { value: 'work' } });
  fireEvent.click(await button('Accept all'));
  await reloaded();
  expect(api.acceptPhoneReview.mock.calls.map(([b]) => [b.contact_id, b.new_type, b.keep_both])).toEqual([
    [8, 'mum', false],
    [9, 'work', false],
  ]);
  // The differing duplicate and the refused one.
  expect(await screen.findByText(/2 numbers were not accepted/)).toBeInTheDocument();
});

test('another failure stops Accept all, is shown, and the list is reloaded', async () => {
  api.getPhoneReviews.mockResolvedValue([item({ duplicate_labels: [] }), item({ contact_id: 9, duplicate_labels: [] })]);
  api.acceptPhoneReview.mockRejectedValue(new ApiError('boom', 'DATABASE_ERROR', 500));
  renderPage();
  fireEvent.click(await button('Accept all'));
  expect(await screen.findByText('boom')).toBeInTheDocument();
  await reloaded();
  expect(api.acceptPhoneReview).toHaveBeenCalledTimes(1);
});

test('a failed load shows the error', async () => {
  api.getPhoneReviews.mockRejectedValue(new Error('offline'));
  renderPage();
  expect(await screen.findByText('offline')).toBeInTheDocument();
  expect(screen.queryByText('Nothing to review')).not.toBeInTheDocument();
});

test('Accept all skips a duplicate whose label differs from the edited field', async () => {
  api.getPhoneReviews.mockResolvedValue([item({ duplicate_labels: ['mum'] }), item({ contact_id: 9, duplicate_labels: [] })]);
  renderPage();
  await button('Accept all');
  fireEvent.change(screen.getAllByRole('combobox', { name: 'Label' })[0], { target: { value: 'work' } });
  fireEvent.click(await button('Accept all'));
  await reloaded();
  expect(api.acceptPhoneReview.mock.calls.map(([b]) => b.contact_id)).toEqual([9]);
});

test('a card keeps its field when an earlier one leaves the list', async () => {
  const other = item({ contact_id: 9, firstname: 'Bob', duplicate_labels: [] });
  api.getPhoneReviews.mockResolvedValueOnce([item(), other]).mockResolvedValue([other]);
  renderPage();
  await button('Accept all');
  const field = screen.getAllByRole('combobox', { name: 'Label' })[1];
  fireEvent.click(screen.getAllByRole('button', { name: 'Accept' })[0]);
  await waitFor(() => expect(screen.getAllByRole('combobox', { name: 'Label' })).toHaveLength(1));
  expect(label()).toBe(field);
});

test('the label is limited to 30 characters and locked while a write runs', async () => {
  api.acceptPhoneReview.mockReturnValue(new Promise(() => {}));
  renderPage();
  const accept = await button('Accept');
  expect(label()).toHaveAttribute('maxlength', '30');
  fireEvent.click(accept);
  expect(label()).toBeDisabled();
});

test('no stale card stays when the reload after a 409 fails', async () => {
  api.acceptPhoneReview.mockRejectedValue(conflict());
  api.getPhoneReviews.mockResolvedValueOnce([item()]).mockRejectedValue(new Error('offline'));
  renderPage();
  fireEvent.click(await button('Accept'));
  expect(await screen.findByText('offline')).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'Ann Lee' })).not.toBeInTheDocument();
});

test('each card is a group named after its contact', async () => {
  api.getPhoneReviews.mockResolvedValue([item(), item({ contact_id: 9, firstname: 'Bob' })]);
  renderPage();
  const bob = await screen.findByRole('group', { name: 'Bob Lee' });
  fireEvent.click(within(bob).getByRole('button', { name: 'Accept' }));
  expect(api.acceptPhoneReview).toHaveBeenCalledWith(expect.objectContaining({ contact_id: 9 }));
  await reloaded();
});
