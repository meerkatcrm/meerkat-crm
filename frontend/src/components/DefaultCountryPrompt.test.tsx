import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { SnackbarProvider } from '../context/SnackbarContext';
import DefaultCountryPrompt from './DefaultCountryPrompt';

const api = vi.hoisted(() => ({
  getCurrentUser: vi.fn(),
  getDefaultCountry: vi.fn(),
  updateDefaultCountry: vi.fn(),
  browserCountry: vi.fn(),
}));
vi.mock('../api/admin', () => ({ getCurrentUser: api.getCurrentUser }));
vi.mock('../api/users', () => ({
  getDefaultCountry: api.getDefaultCountry,
  updateDefaultCountry: api.updateDefaultCountry,
}));
vi.mock('../utils/phoneCountry', async (original) => ({
  ...(await original<typeof import('../utils/phoneCountry')>()),
  browserCountry: api.browserCountry,
}));

beforeEach(() => {
  i18n.changeLanguage('en');
  api.getCurrentUser.mockResolvedValue({ default_country: null });
  api.getDefaultCountry.mockResolvedValue({ default_country: null, countries: ['DE', 'FR'] });
  api.updateDefaultCountry.mockResolvedValue(undefined);
  api.browserCountry.mockReturnValue('FR');
});

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function renderPrompt() {
  return render(
    <I18nextProvider i18n={i18n}>
      <SnackbarProvider>
        <DefaultCountryPrompt />
      </SnackbarProvider>
    </I18nextProvider>
  );
}

const closed = () => waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

test('proposes the browser country and saves it only once confirmed', async () => {
  renderPrompt();
  // The select is empty until it has read the country list itself, which a loaded
  // machine can take more than the default second to do.
  await waitFor(() => expect(screen.getByRole('combobox')).toHaveTextContent('France'), { timeout: 4000 });
  expect(api.updateDefaultCountry).not.toHaveBeenCalled();

  fireEvent.click(screen.getByRole('button', { name: 'Confirm' }));
  await closed();
  expect(api.updateDefaultCountry).toHaveBeenCalledWith('FR');
});

test('None is saved as the empty string', async () => {
  renderPrompt();
  fireEvent.click(await screen.findByRole('button', { name: 'None' }));
  await closed();
  expect(api.updateDefaultCountry).toHaveBeenCalledWith('');
});

test('a browser region the server does not know is not proposed', async () => {
  api.browserCountry.mockReturnValue('419');
  renderPrompt();
  expect(await screen.findByRole('button', { name: 'Confirm' })).toBeDisabled();
});

test('a failed save says so, and the prompt can then be retried or closed', async () => {
  const log = vi.spyOn(console, 'error').mockImplementation(() => {});
  api.updateDefaultCountry.mockRejectedValue(new Error('500'));
  renderPrompt();
  const confirm = await screen.findByRole('button', { name: 'Confirm' });
  expect(screen.queryByRole('button', { name: 'Close' })).not.toBeInTheDocument();
  fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
  expect(screen.getByRole('dialog')).toBeInTheDocument();

  fireEvent.click(confirm);
  expect(await screen.findByText(/Choose the country again/)).toBeInTheDocument();
  expect(confirm).toBeEnabled();

  fireEvent.click(screen.getByRole('button', { name: 'Close' }));
  await closed();
  log.mockRestore();
});

test('Escape closes the prompt after a failed save', async () => {
  const log = vi.spyOn(console, 'error').mockImplementation(() => {});
  api.updateDefaultCountry.mockRejectedValue(new Error('500'));
  renderPrompt();
  fireEvent.click(await screen.findByRole('button', { name: 'None' }));
  await screen.findByRole('button', { name: 'Close' });
  fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
  await closed();
  log.mockRestore();
});

test('the buttons are disabled while a save is in flight', async () => {
  api.updateDefaultCountry.mockReturnValue(new Promise(() => {}));
  renderPrompt();
  fireEvent.click(await screen.findByRole('button', { name: 'Confirm' }));
  expect(screen.getByRole('button', { name: 'Confirm' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'None' })).toBeDisabled();
});

test.each(['', 'FR'])('asks nothing once the user has chosen %j', async (chosen) => {
  api.getCurrentUser.mockResolvedValue({ default_country: chosen });
  const { container } = renderPrompt();
  await waitFor(() => expect(api.getCurrentUser).toHaveBeenCalled());
  expect(container).toBeEmptyDOMElement();
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(api.getDefaultCountry).not.toHaveBeenCalled();
});
