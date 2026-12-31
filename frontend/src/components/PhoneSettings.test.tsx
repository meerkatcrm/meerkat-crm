import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor, within } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { SnackbarProvider } from '../context/SnackbarContext';
import PhoneSettings from './PhoneSettings';

const api = vi.hoisted(() => ({ getCurrentUser: vi.fn(), updatePhoneSettings: vi.fn() }));
vi.mock('../api/admin', () => ({ getCurrentUser: api.getCurrentUser }));
vi.mock('../api/users', () => ({ updatePhoneSettings: api.updatePhoneSettings }));

beforeEach(() => {
  i18n.changeLanguage('en');
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

test('each choice saves both settings', async () => {
  api.getCurrentUser.mockResolvedValue({ default_country: '', phone_sync_typed: false, phone_countries: ['FR'] });
  render(
    <I18nextProvider i18n={i18n}>
      <SnackbarProvider>
        <PhoneSettings />
      </SnackbarProvider>
    </I18nextProvider>
  );

  fireEvent.mouseDown(await screen.findByRole('combobox', { name: 'Default country' }));
  fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: 'France' }));
  await waitFor(() => expect(api.updatePhoneSettings).toHaveBeenCalledWith({ default_country: 'FR', sync_typed: false }));

  fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Numbers sent by sync' }));
  fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: 'As typed' }));
  await waitFor(() => expect(api.updatePhoneSettings).toHaveBeenLastCalledWith({ default_country: 'FR', sync_typed: true }));
});

test('a failed save shows what the server holds, not an older snapshot', async () => {
  api.getCurrentUser
    .mockResolvedValueOnce({ default_country: '', phone_sync_typed: false, phone_countries: ['FR'] })
    .mockResolvedValue({ default_country: '', phone_sync_typed: true, phone_countries: ['FR'] });
  api.updatePhoneSettings.mockRejectedValue(new Error('nope'));
  render(
    <I18nextProvider i18n={i18n}>
      <SnackbarProvider>
        <PhoneSettings />
      </SnackbarProvider>
    </I18nextProvider>
  );

  fireEvent.mouseDown(await screen.findByRole('combobox', { name: 'Default country' }));
  fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: 'France' }));
  await waitFor(() => expect(screen.getByRole('combobox', { name: 'Numbers sent by sync' })).toHaveTextContent('As typed'));
});
