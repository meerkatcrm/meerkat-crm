import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { SnackbarProvider } from '../context/SnackbarContext';
import McpSettings from './McpSettings';

const api = vi.hoisted(() => ({ getCurrentUser: vi.fn(), updateMcpEnabled: vi.fn() }));
vi.mock('../api/admin', () => ({ getCurrentUser: api.getCurrentUser }));
vi.mock('../api/users', () => ({ updateMcpEnabled: api.updateMcpEnabled }));

beforeEach(() => {
  i18n.changeLanguage('en');
  api.updateMcpEnabled.mockImplementation(async (enabled: boolean) => enabled);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function renderCard() {
  render(
    <I18nextProvider i18n={i18n}>
      <SnackbarProvider>
        <McpSettings />
      </SnackbarProvider>
    </I18nextProvider>
  );
}

test('the server is off until the user turns it on, and the URL shows only while on', async () => {
  api.getCurrentUser.mockResolvedValue({});
  renderCard();

  const toggle = await screen.findByRole('switch', { name: 'Allow AI assistants to connect' });
  expect(toggle).not.toBeChecked();
  expect(screen.queryByLabelText('Server URL')).toBeNull();

  fireEvent.click(toggle);
  await waitFor(() => expect(api.updateMcpEnabled).toHaveBeenCalledWith(true));
  expect(await screen.findByLabelText('Server URL')).toHaveValue(`${window.location.origin}/api/v1/mcp`);
  expect(screen.getByLabelText('Server URL, full tool set')).toHaveValue(`${window.location.origin}/api/v1/mcp/full`);

  fireEvent.click(toggle);
  await waitFor(() => expect(api.updateMcpEnabled).toHaveBeenCalledWith(false));
  await waitFor(() => expect(screen.queryByLabelText('Server URL')).toBeNull());
});

test('a server that is on shows as on', async () => {
  api.getCurrentUser.mockResolvedValue({ mcp_enabled: true });
  renderCard();
  expect(await screen.findByRole('switch', { name: 'Allow AI assistants to connect' })).toBeChecked();
});
