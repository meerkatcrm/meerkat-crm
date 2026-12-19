import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor, within } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import { SnackbarProvider } from '../context/SnackbarContext';
import IcsFeedSettings from './IcsFeedSettings';

const api = vi.hoisted(() => ({
  getIcsFeed: vi.fn(),
  createIcsFeed: vi.fn(),
  revokeIcsFeed: vi.fn(),
}));
vi.mock('../api/icsFeed', () => api);

const none = { enabled: false, created_at: null, last_fetched_at: null };
const active = { enabled: true, created_at: '2026-03-04T12:00:00Z', last_fetched_at: null };
const url = 'https://crm.example.com/ics/secret.ics';

beforeEach(() => {
  i18n.changeLanguage('en');
  window.localStorage.setItem('dateFormat', 'eu');
  api.createIcsFeed.mockResolvedValue({ feed: active, url });
  api.revokeIcsFeed.mockResolvedValue(undefined);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function renderCard() {
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <SnackbarProvider>
          <IcsFeedSettings />
        </SnackbarProvider>
      </DateFormatProvider>
    </I18nextProvider>
  );
}

test('creating the feed shows its URL once', async () => {
  api.getIcsFeed.mockResolvedValueOnce(none).mockResolvedValue(active);
  renderCard();

  fireEvent.click(await screen.findByRole('button', { name: 'Create feed URL' }));

  const dialog = await screen.findByRole('dialog');
  expect(within(dialog).getByRole('textbox', { name: 'Calendar feed URL' })).toHaveValue(url);
  fireEvent.click(within(dialog).getByRole('button', { name: 'Done, I saved it' }));

  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  expect(screen.getByText('Feed active since 04.03.2026.')).toBeInTheDocument();
  expect(screen.getByText('Not fetched yet.')).toBeInTheDocument();
  expect(screen.queryByDisplayValue(url)).not.toBeInTheDocument();
});

test('an active feed shows when it was last fetched, in the user\'s date format', async () => {
  api.getIcsFeed.mockResolvedValue({ ...active, last_fetched_at: '2026-03-05T12:00:00Z' });
  renderCard();

  expect(await screen.findByText(/^Last fetched: 05\.03\.2026/)).toBeInTheDocument();
});

test('a new URL is created only after confirming', async () => {
  api.getIcsFeed.mockResolvedValue(active);
  renderCard();

  fireEvent.click(await screen.findByRole('button', { name: 'New URL' }));
  const confirm = await screen.findByRole('dialog');
  expect(api.createIcsFeed).not.toHaveBeenCalled();
  fireEvent.click(within(confirm).getByRole('button', { name: 'New URL' }));

  expect(await screen.findByDisplayValue(url)).toBeInTheDocument();
});

test('revoking asks first, then removes the feed', async () => {
  api.getIcsFeed.mockResolvedValueOnce(active).mockResolvedValue(none);
  renderCard();

  fireEvent.click(await screen.findByRole('button', { name: 'Revoke feed' }));
  const confirm = await screen.findByRole('dialog');
  expect(api.revokeIcsFeed).not.toHaveBeenCalled();
  fireEvent.click(within(confirm).getByRole('button', { name: 'Revoke feed' }));

  expect(await screen.findByText('No calendar feed yet.')).toBeInTheDocument();
  expect(api.revokeIcsFeed).toHaveBeenCalledTimes(1);
});

test('a failed load shows the error and no buttons', async () => {
  api.getIcsFeed.mockRejectedValue(new Error('boom'));
  renderCard();

  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(screen.queryByRole('button')).not.toBeInTheDocument();
});
