import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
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
      <DefaultCountryPrompt />
    </I18nextProvider>
  );
}

const closed = () => waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

test('proposes the browser country and saves it only once confirmed', async () => {
  renderPrompt();
  expect(await screen.findByRole('combobox')).toHaveTextContent('France');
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

test('a failed save keeps the prompt open to try again', async () => {
  const log = vi.spyOn(console, 'error').mockImplementation(() => {});
  api.updateDefaultCountry.mockRejectedValue(new Error('500'));
  renderPrompt();
  fireEvent.click(await screen.findByRole('button', { name: 'Confirm' }));
  await waitFor(() => expect(log).toHaveBeenCalled());
  expect(screen.getByRole('dialog')).toBeInTheDocument();
  log.mockRestore();
});

test.each(['', 'FR'])('asks nothing once the user has chosen %j', async (chosen) => {
  api.getCurrentUser.mockResolvedValue({ default_country: chosen });
  const { container } = renderPrompt();
  await waitFor(() => expect(api.getCurrentUser).toHaveBeenCalled());
  expect(container).toBeEmptyDOMElement();
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(api.getDefaultCountry).not.toHaveBeenCalled();
});
