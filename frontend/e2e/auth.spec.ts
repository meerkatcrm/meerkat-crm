import { test, expect, LOGGED_OUT, loginUser } from './fixtures';
import { TEST_USER } from './global-setup';

// Auth flows must start from logged-out browser
test.use({ storageState: LOGGED_OUT });

test.describe('Authentication', () => {
  test.describe('Login', () => {
    test('should login successfully with valid credentials @001-US2', async ({ page }) => {
      await page.goto('/');

      await page.getByLabel(/username or email/i).fill(TEST_USER.username);
      await page.getByLabel(/password/i).fill(TEST_USER.password);
      await page.getByRole('button', { name: /login/i }).click();

      // Should show dashboard after login
      await expect(page.getByRole('heading', { name: /dashboard/i })).toBeVisible({ timeout: 10000 });
    });

    test('should show error with invalid credentials @001-US2', async ({ page }) => {
      await page.goto('/');

      await page.getByLabel(/username or email/i).fill('wronguser');
      await page.getByLabel(/password/i).fill('wrongpass');
      await page.getByRole('button', { name: /login/i }).click();

      await expect(page.getByText(/invalid|incorrect|failed/i)).toBeVisible({ timeout: 5000 });
    });

    test('should stay on login page with empty credentials @001-US2', async ({ page }) => {
      const loginRequests: string[] = [];
      page.on('request', (request) => {
        if (request.method() === 'POST' && request.url().endsWith('/login')) {
          loginRequests.push(request.url());
        }
      });
      await page.goto('/');

      // Required fields prevent submission; we should remain on the login page.
      await page.getByRole('button', { name: /login/i }).click();
      await expect(page.getByLabel(/username or email/i)).toHaveJSProperty('validity.valueMissing', true);
      await expect(page.getByRole('heading', { name: /login/i })).toBeVisible();
      expect(loginRequests).toEqual([]);
    });
  });

  test.describe('Logout', () => {
    test('should logout successfully @001-US3', async ({ page }) => {
      await loginUser(page);

      await page.getByRole('button', { name: /logout/i }).click();

      // Should show login form again
      await expect(page.getByRole('heading', { name: /login/i })).toBeVisible({ timeout: 10000 });
    });
  });

  test.describe('Registration', () => {
    test('should register a new account end-to-end @001-US1', async ({ page }) => {
      // Unique credentials so the test is repeatable across runs.
      const unique = Date.now();
      const username = `e2e_reg_${unique}`;
      const email = `e2e_reg_${unique}@example.com`;

      await page.goto('/');
      await page.getByRole('link', { name: /register|account/i }).click();
      await expect(page.getByRole('heading', { name: /register/i })).toBeVisible();

      await page.getByLabel(/username/i).fill(username);
      await page.getByLabel(/email/i).fill(email);
      await page.getByLabel(/^password/i).fill('RegPassword123!');
      await page.getByLabel(/^confirm password/i).fill('RegPassword123!');
      await page.getByRole('button', { name: /register/i }).click();

      // Success alert appears, then the app redirects to the login page.
      await expect(page.getByRole('heading', { name: /login/i })).toBeVisible({ timeout: 10000 });

      // The freshly registered account can actually log in.
      await page.getByLabel(/username or email/i).fill(username);
      await page.getByLabel(/password/i).fill('RegPassword123!');
      await page.getByRole('button', { name: /login/i }).click();
      await expect(page.getByRole('heading', { name: /dashboard/i })).toBeVisible({ timeout: 10000 });
    });
  });

  test('a signed-out user who opens a page is asked to sign in @001-US7', async ({ page }) => {
    await page.goto('/contacts');
    await expect(page.getByRole('heading', { name: /login/i })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Contacts' })).toBeHidden();
  });
});

test.describe('Device sign-in for native apps', () => {
  test('a signed-out user lands on the approval page after login, and the app gets its token once @001-US8', async ({ page, request }) => {
    const started = await (await request.post('/api/v1/device-auth', { data: { name: 'E2E phone' } })).json();

    const link = new URL(started.verification_uri_complete);
    await page.goto(link.pathname + link.search);
    await page.getByLabel(/username or email/i).fill(TEST_USER.username);
    await page.getByLabel(/password/i).fill(TEST_USER.password);
    await page.getByRole('button', { name: /login/i }).click();

    // Back on the approval page, not the dashboard, with the code still in place.
    await expect(page.getByText('E2E phone')).toBeVisible({ timeout: 10000 });
    await expect(page.getByText(started.user_code)).toBeVisible();
    await page.getByRole('button', { name: 'Approve' }).click();
    await expect(page.getByText(/approved/i)).toBeVisible();

    const poll = await request.post('/api/v1/device-auth/token', { data: { device_code: started.device_code } });
    expect(poll.status()).toBe(200);
    expect((await poll.json()).token).toMatch(/^meerkat_/);
    const again = await request.post('/api/v1/device-auth/token', { data: { device_code: started.device_code } });
    expect(again.status()).toBe(400);
  });
});

