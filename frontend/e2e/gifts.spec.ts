import { test, expect, LOGGED_OUT, signInAsNewUser, uniqueUser, createTestContact } from './fixtures';

test.use({ storageState: LOGGED_OUT });

test.describe('Gifts', () => {
  test('a gift idea is kept and then marked as given @005-US6', async ({ page }) => {
    await signInAsNewUser(page, uniqueUser('e2e_gift'));
    const contact = await createTestContact(page.request, { firstname: 'Gina', lastname: 'Gifted' });

    await page.goto(`/contacts/${contact.ID}`);
    await page.getByRole('tab', { name: 'Gifts' }).click();
    await page.getByRole('button', { name: 'Add Gift' }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('textbox', { name: 'Gift' }).fill('Board game');
    await dialog.getByRole('button', { name: 'Save' }).click();
    await expect(dialog).toBeHidden();
    const ideas = page.getByRole('region', { name: 'Ideas' });
    await expect(ideas.getByText('Board game')).toBeVisible();

    await ideas.getByText('Board game').hover();
    await ideas.getByRole('button', { name: 'Mark as given' }).click();
    const given = page.getByRole('region', { name: 'Given' });
    await expect(given.getByText('Board game')).toBeVisible();

    await page.reload();
    await page.getByRole('tab', { name: 'Gifts' }).click();
    await expect(given.getByText('Board game')).toBeVisible();
    await expect(ideas).toBeHidden();
  });
});
