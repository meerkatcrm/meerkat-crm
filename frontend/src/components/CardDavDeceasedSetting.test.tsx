import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { SnackbarProvider } from '../context/SnackbarContext';
import CardDavDeceasedSetting from './CardDavDeceasedSetting';

const api = vi.hoisted(() => ({ getCurrentUser: vi.fn(), updateCardDavHideDeceased: vi.fn() }));
vi.mock('../api/admin', () => ({ getCurrentUser: api.getCurrentUser }));
vi.mock('../api/users', () => ({ updateCardDavHideDeceased: api.updateCardDavHideDeceased }));

beforeEach(() => {
  i18n.changeLanguage('en');
  api.updateCardDavHideDeceased.mockImplementation(async (hide: boolean) => hide);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function renderSetting() {
  render(
    <I18nextProvider i18n={i18n}>
      <SnackbarProvider>
        <CardDavDeceasedSetting />
      </SnackbarProvider>
    </I18nextProvider>
  );
}

test('deceased contacts sync until the user leaves them out', async () => {
  api.getCurrentUser.mockResolvedValue({});
  renderSetting();

  const toggle = await screen.findByRole('switch', { name: 'Leave out deceased contacts' });
  expect(toggle).not.toBeChecked();

  fireEvent.click(toggle);
  await waitFor(() => expect(api.updateCardDavHideDeceased).toHaveBeenCalledWith(true));
  await waitFor(() => expect(toggle).toBeChecked());
});

test('a setting that is on shows as on', async () => {
  api.getCurrentUser.mockResolvedValue({ carddav_hide_deceased: true });
  renderSetting();
  expect(await screen.findByRole('switch', { name: 'Leave out deceased contacts' })).toBeChecked();
});
