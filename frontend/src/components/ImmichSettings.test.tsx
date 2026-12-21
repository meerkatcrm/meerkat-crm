import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor, within } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import { SnackbarProvider } from '../context/SnackbarContext';
import ImmichSettings from './ImmichSettings';

const api = vi.hoisted(() => ({
  getImmichConnection: vi.fn(),
  saveImmichConnection: vi.fn(),
  deleteImmichConnection: vi.fn(),
  startImmichSync: vi.fn(),
}));
vi.mock('../api/immich', () => api);

const none = {
  connected: false, base_url: '', web_url: '', push_birthdays: false, sync_running: false,
  last_synced_at: null, last_sync_error: '', last_sync_stats: null,
};
const connected = { ...none, connected: true, base_url: 'https://immich.example.com', web_url: 'https://immich.example.com' };
const synced = {
  ...connected,
  last_synced_at: '2026-03-05T12:00:00Z',
  last_sync_stats: { linked: 3, photos: 2, birthdays_imported: 1, birthdays_exported: 0 },
};

beforeEach(() => {
  i18n.changeLanguage('en');
  window.localStorage.setItem('dateFormat', 'eu');
  api.saveImmichConnection.mockResolvedValue(connected);
  api.deleteImmichConnection.mockResolvedValue(undefined);
  api.startImmichSync.mockResolvedValue(undefined);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.useRealTimers();
});

function renderCard() {
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <SnackbarProvider>
          <ImmichSettings />
        </SnackbarProvider>
      </DateFormatProvider>
    </I18nextProvider>
  );
}

test('connecting sends the address and the key, and a refusal is shown', async () => {
  api.getImmichConnection.mockResolvedValue(none);
  api.saveImmichConnection.mockRejectedValueOnce(new Error('the API key was refused'));
  renderCard();

  const connect = await screen.findByRole('button', { name: 'Connect' });
  expect(connect).toBeDisabled();
  fireEvent.change(screen.getByLabelText('Server URL'), { target: { value: ' https://immich.example.com ' } });
  fireEvent.change(screen.getByLabelText('API key'), { target: { value: 'secret' } });
  fireEvent.click(connect);

  expect(await screen.findByText('the API key was refused')).toBeInTheDocument();
  expect(api.saveImmichConnection).toHaveBeenCalledWith({ base_url: 'https://immich.example.com', api_key: 'secret' });
  expect(screen.getByLabelText('API key')).toHaveValue('secret');

  api.getImmichConnection.mockResolvedValue(connected);
  fireEvent.click(connect);
  expect(await screen.findByText('Connected to https://immich.example.com.')).toBeInTheDocument();
});

test('the last sync is shown with its counts, in the user\'s date format, and its error', async () => {
  api.getImmichConnection.mockResolvedValue({ ...synced, last_sync_error: 'the server could not be reached' });
  renderCard();

  expect(await screen.findByText(/^Last synced: 05\.03\.2026.*Contacts linked: 3 · Photos imported: 2 · Birthdays imported: 1/)).toBeInTheDocument();
  expect(screen.getByText('Problem during the last sync: the server could not be reached')).toBeInTheDocument();
});

test('a started sync is polled until it is done', async () => {
  api.getImmichConnection
    .mockResolvedValueOnce(connected)
    .mockResolvedValueOnce({ ...connected, sync_running: true })
    .mockResolvedValue(synced);
  renderCard();

  fireEvent.click(await screen.findByRole('button', { name: 'Sync now' }));
  expect(await screen.findByRole('button', { name: 'Syncing…' })).toBeDisabled();
  expect(await screen.findByText(/Contacts linked: 3/, undefined, { timeout: 4000 })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Sync now' })).toBeEnabled();
  expect(api.startImmichSync).toHaveBeenCalledTimes(1);
});

test('the birthday switch saves without asking for the key again', async () => {
  api.getImmichConnection.mockResolvedValue(connected);
  renderCard();

  fireEvent.click(await screen.findByRole('switch', { name: 'Write birthdays to Immich for people that have none' }));
  await waitFor(() =>
    expect(api.saveImmichConnection).toHaveBeenCalledWith({ base_url: 'https://immich.example.com', push_birthdays: true })
  );
});

test('a new API key is saved for the same server, with the settings as they are', async () => {
  api.getImmichConnection.mockResolvedValue({ ...connected, push_birthdays: true });
  renderCard();

  fireEvent.click(await screen.findByRole('button', { name: 'Change API key' }));
  const save = screen.getByRole('button', { name: 'Save' });
  expect(save).toBeDisabled();
  fireEvent.change(screen.getByLabelText('New API key'), { target: { value: ' fresh ' } });
  fireEvent.click(save);

  await waitFor(() =>
    expect(api.saveImmichConnection).toHaveBeenCalledWith({
      base_url: 'https://immich.example.com',
      api_key: 'fresh',
      push_birthdays: true,
    })
  );
  await waitFor(() => expect(screen.queryByLabelText('New API key')).not.toBeInTheDocument());
  expect(api.deleteImmichConnection).not.toHaveBeenCalled();
});

test('disconnecting asks first', async () => {
  api.getImmichConnection.mockResolvedValue(connected);
  renderCard();

  fireEvent.click(await screen.findByRole('button', { name: 'Disconnect' }));
  const dialog = await screen.findByRole('dialog');
  expect(api.deleteImmichConnection).not.toHaveBeenCalled();
  api.getImmichConnection.mockResolvedValue(none);
  fireEvent.click(within(dialog).getByRole('button', { name: 'Disconnect' }));

  expect(await screen.findByRole('button', { name: 'Connect' })).toBeInTheDocument();
  expect(api.deleteImmichConnection).toHaveBeenCalledTimes(1);
});
