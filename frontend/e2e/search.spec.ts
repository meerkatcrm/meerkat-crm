import { test, expect, LOGGED_OUT, signInAsNewUser, uniqueUser, createTestContact, searchContact } from './fixtures';
import { API_BASE_URL } from './global-setup';

test.use({ storageState: LOGGED_OUT });

test.describe('Search', () => {
  test('finds a word in contacts, notes, activities and gifts, and opens the result @008-US1', async ({ page }) => {
    await signInAsNewUser(page, uniqueUser('e2e_search'));
    const contact = await createTestContact(page.request, { firstname: 'Marta', lastname: 'Kite' });
    const date = new Date().toISOString();
    for (const [path, data] of [
      [`/contacts/${contact.ID}/notes`, { content: 'Wants to build a kite', date }],
      ['/activities', { title: 'Kite festival', date, contact_ids: [contact.ID] }],
      ['/gifts', { title: 'Kite string', status: 'idea', contact_ids: [contact.ID] }],
      ['/notes', { content: 'Nothing to find here', date }],
    ] as const) {
      const created = await page.request.post(`${API_BASE_URL}${path}`, { data });
      expect(created.ok(), `${path}: ${await created.text()}`).toBeTruthy();
    }

    await page.goto('/');
    await searchContact(page, 'kite');
    await expect(page.getByRole('region', { name: 'Contacts (1)' }).getByRole('link', { name: /Marta Kite/ })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Activities (1)' }).getByRole('link', { name: /Kite festival/ })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Gifts (1)' }).getByRole('link', { name: /Kite string/ })).toBeVisible();
    await page.getByRole('region', { name: 'Notes (1)' }).getByRole('link', { name: /Wants to build a kite/ }).click();
    await expect(page.getByRole('heading', { name: 'Marta Kite' })).toBeVisible();
  });
});
