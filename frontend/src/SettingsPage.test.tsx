import { test, expect, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor, within } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from './i18n/config';
import SettingsPage from './SettingsPage';
import { SnackbarProvider } from './context/SnackbarContext';

const api = vi.hoisted(() => ({ getDefaultCountry: vi.fn(), updateDefaultCountry: vi.fn() }));
vi.mock('./api/users', () => ({ ...api, updateLanguage: vi.fn(), updateDateFormat: vi.fn() }));
vi.mock('./AppThemeProvider', () => ({
  useThemePreference: () => ({ preference: 'system', setPreference: vi.fn() }),
}));
vi.mock('./DateFormatProvider', () => ({ useDateFormat: () => ({ dateFormat: 'eu', setDateFormat: vi.fn() }) }));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

test('shows the default country and restores it when saving fails', async () => {
  i18n.changeLanguage('en');
  const log = vi.spyOn(console, 'error').mockImplementation(() => {});
  api.getDefaultCountry.mockResolvedValue({ default_country: 'FR', countries: ['DE', 'FR'] });
  api.updateDefaultCountry.mockRejectedValue(new Error('500'));
  render(
    <I18nextProvider i18n={i18n}>
      <SnackbarProvider>
        <SettingsPage />
      </SnackbarProvider>
    </I18nextProvider>
  );

  const select = await screen.findByRole('combobox', { name: 'Default country' });
  await waitFor(() => expect(select).toHaveTextContent('France'));

  fireEvent.mouseDown(select);
  fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: 'Germany' }));

  await waitFor(() => expect(log).toHaveBeenCalled());
  expect(api.updateDefaultCountry).toHaveBeenCalledWith('DE');
  expect(select).toHaveTextContent('France');
  expect(screen.getByText(/Choose the country again/)).toBeInTheDocument();
  log.mockRestore();
});

test('"None" can be chosen when nothing was ever chosen', async () => {
  api.getDefaultCountry.mockResolvedValue({ default_country: null, countries: ['FR'] });
  api.updateDefaultCountry.mockResolvedValue(undefined);
  render(
    <I18nextProvider i18n={i18n}>
      <SnackbarProvider>
        <SettingsPage />
      </SnackbarProvider>
    </I18nextProvider>
  );
  fireEvent.mouseDown(await screen.findByRole('combobox', { name: 'Default country' }));
  fireEvent.click(screen.getByRole('option', { name: 'None' }));
  expect(api.updateDefaultCountry).toHaveBeenCalledWith('');
});
