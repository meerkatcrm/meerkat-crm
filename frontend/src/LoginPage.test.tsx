import { test, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, cleanup, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import './i18n/config';
import LoginPage from './LoginPage';
import RegisterPage from './RegisterPage';
import { parseAuthConfig, DEFAULT_AUTH_CONFIG } from './hooks/useAuthConfig';

const fetchMock = vi.fn();

// The server's answer to GET /auth/config (null: the request fails).
function serveAuthConfig(config: object | null) {
  fetchMock.mockImplementation(async (url: string) =>
    url.endsWith('/auth/config') && config
      ? { ok: true, status: 200, json: async () => config }
      : { ok: false, status: 500, json: async () => ({}) }
  );
}

const renderAt = (ui: React.ReactElement) => render(<MemoryRouter>{ui}</MemoryRouter>);
const authConfigFetched = () =>
  vi.waitFor(() => expect(fetchMock).toHaveBeenCalledWith(expect.stringContaining('/auth/config'), expect.anything()));

beforeEach(() => {
  fetchMock.mockReset();
  vi.stubGlobal('fetch', fetchMock);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

test('password and SSO together: both offered, with the configured provider name', async () => {
  serveAuthConfig({ oidc_enabled: true, oidc_provider_name: 'Pocket ID', password_login_enabled: true, registration_enabled: true });
  renderAt(<LoginPage />);
  expect(await screen.findByRole('button', { name: 'Login with Pocket ID' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Login' })).toBeInTheDocument();
  expect(screen.getByRole('link', { name: /Register/ })).toBeInTheDocument();
});

test('registration disabled hides the register link but keeps the password form', async () => {
  serveAuthConfig({ oidc_enabled: false, password_login_enabled: true, registration_enabled: false });
  renderAt(<LoginPage />);
  await authConfigFetched();
  await vi.waitFor(() => expect(screen.queryByRole('link', { name: /Register/ })).not.toBeInTheDocument());
  expect(screen.getByRole('button', { name: 'Login' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: /Forgot your password/ })).toBeInTheDocument();
});

test('SSO-only shows just the SSO button', async () => {
  serveAuthConfig({ oidc_enabled: true, oidc_provider_name: 'Keycloak', password_login_enabled: false, registration_enabled: false });
  renderAt(<LoginPage />);
  expect(await screen.findByRole('button', { name: 'Login with Keycloak' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Login' })).not.toBeInTheDocument();
  expect(screen.queryByLabelText(/Password/)).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Forgot your password/ })).not.toBeInTheDocument();
  expect(screen.queryByRole('link', { name: /Register/ })).not.toBeInTheDocument();
  expect(screen.queryByText('or')).not.toBeInTheDocument();
});

test('a failed config request keeps password sign-in available', async () => {
  serveAuthConfig(null);
  renderAt(<LoginPage />);
  await authConfigFetched();
  expect(screen.getByRole('button', { name: 'Login' })).toBeInTheDocument();
  expect(screen.getByRole('link', { name: /Register/ })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Login with/ })).not.toBeInTheDocument();
});

test('register page explains when registration is disabled', async () => {
  serveAuthConfig({ oidc_enabled: false, password_login_enabled: true, registration_enabled: false });
  renderAt(<RegisterPage />);
  expect(await screen.findByText(/Registration is disabled on this instance/)).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Back to login' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Register' })).not.toBeInTheDocument();
});

test('register page shows the form when registration is open', async () => {
  serveAuthConfig({ oidc_enabled: false, password_login_enabled: true, registration_enabled: true });
  renderAt(<RegisterPage />);
  await authConfigFetched();
  expect(await screen.findByRole('button', { name: 'Register' })).toBeInTheDocument();
  expect(screen.queryByText(/Registration is disabled/)).not.toBeInTheDocument();
});

test('parseAuthConfig never turns off password sign-in without SSO, and defaults safely', () => {
  expect(parseAuthConfig(null)).toEqual(DEFAULT_AUTH_CONFIG);
  expect(parseAuthConfig({ oidc_enabled: false, password_login_enabled: false }).passwordLoginEnabled).toBe(true);
  expect(parseAuthConfig({ oidc_enabled: true, password_login_enabled: false }).passwordLoginEnabled).toBe(false);
  expect(parseAuthConfig({ oidc_enabled: true }).oidcProviderName).toBe('SSO');
  expect(parseAuthConfig({}).registrationEnabled).toBe(true);
});

// The server's answer to POST /login.
function serveLogin(status: number, body: object) {
  fetchMock.mockImplementation(async (url: string) =>
    url.endsWith('/login')
      ? { ok: false, status, text: async () => JSON.stringify(body), headers: new Headers() }
      : { ok: true, status: 200, json: async () => ({ password_login_enabled: true }) }
  );
}

async function signIn() {
  renderAt(<LoginPage />);
  fireEvent.change(screen.getByLabelText(/Username or Email/), { target: { value: 'anna' } });
  fireEvent.change(screen.getByLabelText(/Password/), { target: { value: 'Correct-horse-1!' } });
  fireEvent.click(screen.getByRole('button', { name: 'Login' }));
}

const locked = (seconds: number) => ({
  error: { code: 'RATE_LIMIT_EXCEEDED', message: 'Too many failed login attempts. Please try again later.', details: { retry_after: seconds } },
});

test('a locked account says that it is locked, and for how long', async () => {
  serveLogin(429, locked(45));
  await signIn();
  expect(await screen.findByText(/locked for about 1 minute, even with the correct password/)).toBeInTheDocument();
  expect(screen.queryByText('Login failed')).not.toBeInTheDocument();
});

test('a longer lock is given in minutes', async () => {
  serveLogin(429, locked(240));
  await signIn();
  expect(await screen.findByText(/locked for about 4 minutes/)).toBeInTheDocument();
});

test('too many requests without a lock asks to wait', async () => {
  serveLogin(429, { error: { code: 'RATE_LIMIT_EXCEEDED', message: 'Rate limit exceeded. Please try again later.' } });
  await signIn();
  expect(await screen.findByText(/Too many login attempts/)).toBeInTheDocument();
});

test('a wrong password is still a failed login', async () => {
  serveLogin(401, { error: { code: 'INVALID_CREDENTIALS', message: 'Invalid credentials' } });
  await signIn();
  expect(await screen.findByText('Login failed')).toBeInTheDocument();
});

async function openRegisterForm() {
  fetchMock.mockImplementation(async (url: string) =>
    url.endsWith('/register')
      ? { ok: true, status: 200, json: async () => ({}) }
      : { ok: true, status: 200, json: async () => ({ password_login_enabled: true, registration_enabled: true }) }
  );
  renderAt(<RegisterPage />);
  fireEvent.change(await screen.findByLabelText(/^Username/), { target: { value: 'anna' } });
  fireEvent.change(screen.getByLabelText(/^Email/), { target: { value: 'anna@example.com' } });
}
const registered = () => fetchMock.mock.calls.some(([url]) => String(url).endsWith('/register'));

test('the register form states the password rules before anything is sent', async () => {
  await openRegisterForm();
  expect(screen.getByText(/At least 15 characters, or 8 or more with/)).toBeInTheDocument();
});

test('the register form asks for the password twice and sends nothing while the two differ', async () => {
  await openRegisterForm();
  fireEvent.change(screen.getByLabelText(/^Password/), { target: { value: 'Correct-horse-1!' } });
  fireEvent.change(screen.getByLabelText(/^Confirm password/), { target: { value: 'Correct-horse-2!' } });
  expect(screen.getByText('Passwords do not match.')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Register' }));
  expect(registered()).toBe(false);

  fireEvent.change(screen.getByLabelText(/^Confirm password/), { target: { value: 'Correct-horse-1!' } });
  expect(screen.queryByText('Passwords do not match.')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Register' }));
  expect(await screen.findByText(/Registration successful/)).toBeInTheDocument();
  const [, init] = fetchMock.mock.calls.find(([url]) => String(url).endsWith('/register'))!;
  expect(JSON.parse(init.body)).toEqual({ email: 'anna@example.com', password: 'Correct-horse-1!', username: 'anna' });
});

const renderLoginAt = (url: string) =>
  render(<MemoryRouter initialEntries={[url]}><LoginPage /></MemoryRouter>);

test('a password in the link is ignored outside the demo', async () => {
  serveAuthConfig({ oidc_enabled: false, password_login_enabled: true, registration_enabled: true });
  renderLoginAt('/login?username=ada&password=secret');
  await authConfigFetched();
  expect(screen.getByLabelText(/Username or Email/)).toHaveValue('ada');
  expect(screen.getByLabelText(/Password/)).toHaveValue('');
});

test('the demo fills in the password of its link', async () => {
  serveAuthConfig({ oidc_enabled: false, password_login_enabled: true, registration_enabled: true, demo_mode: true });
  renderLoginAt('/login?username=demo&password=secret');
  await vi.waitFor(() => expect(screen.getByLabelText(/Password/)).toHaveValue('secret'));
});
