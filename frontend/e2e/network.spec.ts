import { test, expect, LOGGED_OUT, signInAsNewUser, uniqueUser, createTestContact } from './fixtures';

test.describe('Network graph', () => {
  test.use({ storageState: LOGGED_OUT });

  test('shows the graph for a user with contacts, and a message without @009-US1', async ({ page }) => {
    await signInAsNewUser(page, uniqueUser('e2e_network'));
    await page.goto('/network');
    await expect(page.getByRole('alert')).toBeVisible();
    await expect(page.locator('canvas')).toHaveCount(0);

    await createTestContact(page.request, { firstname: 'Graphed', lastname: 'Person', circles: ['Friends'] });
    await page.reload();
    await expect(page.getByRole('heading', { name: 'Contact Network' })).toBeVisible();
    await expect(page.locator('canvas').first()).toBeVisible();
  });
});
