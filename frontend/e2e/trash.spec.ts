import { test, expect, LOGGED_OUT, signInAsNewUser, uniqueUser, createTestContact } from './fixtures';
import { API_BASE_URL } from './global-setup';

test.use({ storageState: LOGGED_OUT });

test.describe('Trash', () => {
  test('a deleted contact can be restored with its notes @003-US5', async ({ page }) => {
    await signInAsNewUser(page, uniqueUser('e2e_trash'));
    const contact = await createTestContact(page.request, { firstname: 'Tess', lastname: 'Trashed' });
    const note = await page.request.post(`${API_BASE_URL}/contacts/${contact.ID}/notes`, {
      data: { content: 'Tess likes tea', date: new Date().toISOString() },
    });
    expect(note.ok()).toBeTruthy();
    expect((await page.request.delete(`${API_BASE_URL}/contacts/${contact.ID}`)).ok()).toBeTruthy();

    await page.goto('/contacts');
    await page.getByRole('button', { name: 'Trash' }).click();
    await expect(page.getByText('Tess Trashed')).toBeVisible();
    await page.getByRole('button', { name: 'Restore' }).click();
    await expect(page.getByText('The trash is empty.')).toBeVisible();

    await page.getByRole('button', { name: 'Contacts', exact: true }).click();
    await page.getByRole('link', { name: 'Tess Trashed' }).click();
    await expect(page.getByRole('heading', { name: 'Tess Trashed' })).toBeVisible();
    await expect(page.getByText('Tess likes tea')).toBeVisible();
  });
});
