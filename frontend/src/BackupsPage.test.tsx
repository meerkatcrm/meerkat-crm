import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { I18nextProvider } from 'react-i18next';
import i18n from './i18n/config';
import { DateFormatProvider } from './DateFormatProvider';
import { SnackbarProvider } from './context/SnackbarContext';
import BackupsPage from './BackupsPage';
import type { Backups } from './api/backups';

const api = vi.hoisted(() => ({
  getBackups: vi.fn(),
  createBackup: vi.fn(),
  deleteBackup: vi.fn(),
  backupDownloadUrl: (id: number) => `/api/v1/admin/backups/${id}/download`,
}));
vi.mock('./api/backups', () => api);

const auth = vi.hoisted(() => ({ isAdmin: vi.fn() }));
vi.mock('./auth', () => auth);

const navigate = vi.hoisted(() => vi.fn());
vi.mock('react-router-dom', async (original) => ({ ...(await original<typeof import('react-router-dom')>()), useNavigate: () => navigate }));

const backups: Backups = {
  enabled: true,
  time: '02:30',
  timezone: 'Europe/Berlin',
  retention_count: 7,
  directory: '/app/data/backups',
  backups: [
    { id: 20260305023000, name: 'meerkat-backup-20260305-023000.tar.gz', size: 3 * 1024 * 1024, created_at: '2026-03-05T12:00:00' },
    { id: 20260304023000, name: 'meerkat-backup-20260304-023000.tar.gz', size: 512, created_at: '2026-03-04T12:00:00' },
  ],
};

beforeEach(() => {
  i18n.changeLanguage('en');
  window.localStorage.setItem('dateFormat', 'eu');
  auth.isAdmin.mockReturnValue(true);
  api.getBackups.mockResolvedValue(backups);
  api.createBackup.mockResolvedValue(backups.backups[0]);
  api.deleteBackup.mockResolvedValue(undefined);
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
            <BackupsPage />
          </MemoryRouter>
        </SnackbarProvider>
      </DateFormatProvider>
    </I18nextProvider>
  );
}

test('lists the backups with dates in the user format, sizes and the schedule', async () => {
  renderPage();

  expect(await screen.findByText('05.03.2026 12:00')).toBeInTheDocument();
  expect(screen.getByText('meerkat-backup-20260305-023000.tar.gz · 3.0 MB')).toBeInTheDocument();
  expect(screen.getByText('meerkat-backup-20260304-023000.tar.gz · 512 B')).toBeInTheDocument();
  expect(
    screen.getByText(
      'A backup is made every day at 02:30 (Europe/Berlin). The 7 most recent backups are kept. They are stored on the server in /app/data/backups.'
    )
  ).toBeInTheDocument();
  expect(screen.getAllByRole('link', { name: 'Download' })[0]).toHaveAttribute('href', '/api/v1/admin/backups/20260305023000/download');
});

test('says so when there are none and none is made automatically', async () => {
  api.getBackups.mockResolvedValue({ ...backups, enabled: false, retention_count: 1, backups: [] });
  renderPage();

  expect(await screen.findByText('There are no backups yet.')).toBeInTheDocument();
  expect(screen.getByText(/No backup is made automatically \(BACKUP_ENABLED\)\. Only the most recent backup is kept\./)).toBeInTheDocument();
});

test('does not describe a schedule it has not loaded', async () => {
  api.getBackups.mockRejectedValue(new Error('boom'));
  renderPage();

  expect(await screen.findByText(/boom|error/i, { selector: '.MuiAlert-message' })).toBeInTheDocument();
  expect(screen.queryByText(/made every day|made automatically/)).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Back up now' })).toBeDisabled();
});

test('makes a backup and reloads the list', async () => {
  renderPage();
  await screen.findByText('05.03.2026 12:00');

  fireEvent.click(screen.getByRole('button', { name: 'Back up now' }));

  expect(await screen.findByText('Backup created')).toBeInTheDocument();
  expect(api.createBackup).toHaveBeenCalledTimes(1);
  await waitFor(() => expect(api.getBackups).toHaveBeenCalledTimes(2));
});

test('deletes a backup only after confirming', async () => {
  renderPage();
  await screen.findByText('05.03.2026 12:00');

  fireEvent.click(screen.getAllByRole('button', { name: 'Delete' })[1]);
  const dialog = await screen.findByRole('dialog');
  expect(within(dialog).getByText('Delete the backup of 04.03.2026 12:00? This cannot be undone.')).toBeInTheDocument();
  expect(api.deleteBackup).not.toHaveBeenCalled();

  fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));

  expect(await screen.findByText('Backup deleted')).toBeInTheDocument();
  expect(api.deleteBackup).toHaveBeenCalledWith(20260304023000);
});

test('sends anyone who is no administrator away', async () => {
  auth.isAdmin.mockReturnValue(false);
  renderPage();

  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/'));
});
