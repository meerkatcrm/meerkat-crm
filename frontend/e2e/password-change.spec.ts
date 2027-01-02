import { test, expect, LOGGED_OUT, loginUser, signInAsNewUser, uniqueUser } from './fixtures';

test.use({ storageState: LOGGED_OUT });

test.describe('Password change', () => {
  test('the new password signs in, the old one does not @001-US5', async ({ page }) => {
    const user = uniqueUser('e2e_pw');
    const newPassword = 'NewE2ePass456!';
    await signInAsNewUser(page, user);

    await page.goto('/settings');
    await page.getByLabel('Current password').fill(user.password);
    await page.getByLabel(/^New password/).fill(newPassword);
    await page.getByLabel('Confirm new password').fill(newPassword);
    await page.getByRole('button', { name: 'Update password' }).click();
    await expect(page.getByText(/Password updated successfully/)).toBeVisible();

    await page.context().clearCookies();
    await page.goto('/');
    await page.getByLabel(/username or email/i).fill(user.username);
    await page.getByLabel(/password/i).fill(user.password);
    await page.getByRole('button', { name: /login/i }).click();
    await expect(page.getByRole('alert')).toBeVisible();

    await loginUser(page, { ...user, password: newPassword });
  });
});
