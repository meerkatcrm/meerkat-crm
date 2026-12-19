import { test, expect, vi, afterEach } from 'vitest';
import { render, screen, cleanup, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import './i18n/config';
import DeviceAuthPage from './DeviceAuthPage';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

test('shows which app asks, warns about full access, and approves only on click', async () => {
  const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) => ({
    ok: true,
    status: 200,
    text: async () => JSON.stringify({ name: 'Meerkat for iPhone', message: 'ok' }),
  }));
  vi.stubGlobal('fetch', fetchMock);

  render(
    <MemoryRouter initialEntries={['/device?user_code=bcdf-ghjk']}>
      <DeviceAuthPage />
    </MemoryRouter>
  );

  expect(await screen.findByText('Meerkat for iPhone')).toBeInTheDocument();
  expect(screen.getByText(/BCDF-GHJK/)).toBeInTheDocument();
  expect(screen.getByText(/full access to your account/)).toBeInTheDocument();
  expect(fetchMock).toHaveBeenCalledTimes(1); // only the lookup: nothing is decided yet

  fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
  expect(await screen.findByText(/^Approved\./)).toBeInTheDocument();
  const [url, init] = fetchMock.mock.calls[1];
  expect(url).toMatch(/\/device-auth\/approve$/);
  expect(init).toMatchObject({ method: 'POST', body: JSON.stringify({ user_code: 'bcdf-ghjk' }) });
});
