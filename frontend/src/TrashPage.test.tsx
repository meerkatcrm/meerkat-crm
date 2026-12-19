import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { I18nextProvider } from 'react-i18next';
import i18n from './i18n/config';
import { DateFormatProvider } from './DateFormatProvider';
import { SnackbarProvider } from './context/SnackbarContext';
import TrashPage from './TrashPage';
import type { Trash } from './api/trash';

const api = vi.hoisted(() => ({
  getTrash: vi.fn(),
  restoreTrashedContact: vi.fn(),
  purgeTrashedContact: vi.fn(),
  emptyTrash: vi.fn(),
}));
vi.mock('./api/trash', () => api);

const trash: Trash = {
  retention_days: 30,
  contacts: [
    { ID: 7, firstname: 'Ada', lastname: 'Lovelace', nickname: '', deleted_at: '2026-03-04T12:00:00Z', purge_at: '2026-04-03T12:00:00Z' },
    { ID: 8, firstname: 'Bob', lastname: '', nickname: '', deleted_at: '2026-03-05T12:00:00Z', purge_at: '2026-04-04T12:00:00Z' },
  ],
};

beforeEach(() => {
  i18n.changeLanguage('en');
  window.localStorage.setItem('dateFormat', 'eu');
  api.getTrash.mockResolvedValue(trash);
  api.restoreTrashedContact.mockResolvedValue(undefined);
  api.purgeTrashedContact.mockResolvedValue(undefined);
  api.emptyTrash.mockResolvedValue(2);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function renderPage() {
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <SnackbarProvider>
          <MemoryRouter>
            <TrashPage />
          </MemoryRouter>
        </SnackbarProvider>
      </DateFormatProvider>
    </I18nextProvider>
  );
}

test('lists deleted contacts with dates in the user format', async () => {
  renderPage();

  expect(await screen.findByText('Ada Lovelace')).toBeInTheDocument();
  expect(screen.getByText('Deleted on 04.03.2026 · deleted for good on 03.04.2026')).toBeInTheDocument();
  expect(screen.getByText(/stay here for 30 days/)).toBeInTheDocument();
});

test('says so when the trash is empty and is never emptied automatically', async () => {
  api.getTrash.mockResolvedValue({ retention_days: 0, contacts: [] });
  renderPage();

  expect(await screen.findByText('The trash is empty.')).toBeInTheDocument();
  expect(screen.getByText(/until you delete them for good/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Empty trash' })).toBeDisabled();
});

test('does not claim a retention it has not loaded', async () => {
  api.getTrash.mockRejectedValue(new Error('boom'));
  renderPage();

  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(screen.queryByText(/until you delete them for good/)).not.toBeInTheDocument();
  expect(screen.queryByText(/stay here for/)).not.toBeInTheDocument();
});

test('restores a contact and reloads the list', async () => {
  renderPage();
  await screen.findByText('Ada Lovelace');

  fireEvent.click(screen.getAllByRole('button', { name: 'Restore' })[0]);

  await waitFor(() => expect(api.restoreTrashedContact).toHaveBeenCalledWith(7));
  expect(await screen.findByText('Ada Lovelace was restored.')).toBeInTheDocument();
  expect(api.getTrash).toHaveBeenCalledTimes(2);
});

test('deletes for good only after confirming', async () => {
  renderPage();
  await screen.findByText('Bob');

  fireEvent.click(screen.getAllByRole('button', { name: 'Delete for good' })[1]);
  const dialog = await screen.findByRole('dialog');
  expect(within(dialog).getByText(/Delete Bob for good\?/)).toBeInTheDocument();
  expect(api.purgeTrashedContact).not.toHaveBeenCalled();

  fireEvent.click(within(dialog).getByRole('button', { name: 'Delete for good' }));
  await waitFor(() => expect(api.purgeTrashedContact).toHaveBeenCalledWith(8));
});

test('empties the trash after confirming, and not when cancelled', async () => {
  renderPage();
  await screen.findByText('Ada Lovelace');

  fireEvent.click(screen.getByRole('button', { name: 'Empty trash' }));
  let dialog = await screen.findByRole('dialog');
  expect(within(dialog).getByText(/Delete all 2 contacts/)).toBeInTheDocument();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  expect(api.emptyTrash).not.toHaveBeenCalled();

  fireEvent.click(screen.getByRole('button', { name: 'Empty trash' }));
  dialog = await screen.findByRole('dialog');
  fireEvent.click(within(dialog).getByRole('button', { name: 'Empty trash' }));
  await waitFor(() => expect(api.emptyTrash).toHaveBeenCalled());
});
