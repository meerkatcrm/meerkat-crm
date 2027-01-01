import { test, expect, LOGGED_OUT, signInAsNewUser, uniqueUser, searchContact, loginAsNewUser, createTestContact } from './fixtures';

// The whole path once, in the browser. That no route at all lets one user read or change
// another user's data is proven in backend/routes/invariants_test.go and routes_test.go.
test.describe('Multi-user isolation', () => {
  test.use({ storageState: LOGGED_OUT });

  test('a user finds nothing of another user, in lists, search or by address @002-US1', async ({ page }) => {
    const owner = await loginAsNewUser(uniqueUser('e2e_owner'));
    const contact = await createTestContact(owner, { firstname: 'Private', lastname: 'Person' });
    await owner.dispose();

    await signInAsNewUser(page, uniqueUser('e2e_stranger'));
    await createTestContact(page.request, { firstname: 'Own', lastname: 'Contact' });
    await page.goto('/contacts');
    await expect(page.getByRole('link', { name: 'Own Contact' })).toBeVisible();
    await expect(page.getByText('Private Person')).toBeHidden();

    await searchContact(page, 'Person');
    await expect(page.getByText('No results for “Person”')).toBeVisible();

    const refused = page.waitForResponse((r) => new URL(r.url()).pathname === `/api/v1/contacts/${contact.ID}`);
    await page.goto(`/contacts/${contact.ID}`);
    expect((await refused).status()).toBe(404);
    await expect(page.getByText('Private')).toBeHidden();
  });
});
