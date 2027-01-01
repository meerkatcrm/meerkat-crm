import { test as setup, expect } from '@playwright/test';
import { STORAGE_STATE, TEST_USER } from './global-setup';

setup('authenticate', async ({ page }) => {
  await page.goto('/');

  await page.getByLabel(/username or email/i).fill(TEST_USER.username);
  await page.getByLabel(/password/i).fill(TEST_USER.password);
  await page.getByRole('button', { name: /login/i }).click();

  // Landing on the dashboard confirms both the cookie and cached user info are set.
  await expect(page.getByRole('heading', { name: /dashboard/i })).toBeVisible({
    timeout: 15000,
  });

  await page.context().storageState({ path: STORAGE_STATE });
});
