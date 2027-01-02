import { test, expect, LOGGED_OUT, signInAsNewUser, uniqueUser, createTestContact, acceptConfirm } from './fixtures';

test.use({ storageState: LOGGED_OUT });

test.describe('Circles', () => {
  test('a circle is created, filled, renamed and deleted, and its contacts stay @004-US1 @004-US2', async ({ page }) => {
    await signInAsNewUser(page, uniqueUser('e2e_circles'));
    await createTestContact(page.request, { firstname: 'Cleo', lastname: 'Climber' });

    await page.goto('/circles');
    await page.getByRole('button', { name: 'New circle' }).click();
    let dialog = page.getByRole('dialog');
    await dialog.getByRole('textbox', { name: 'Name' }).fill('Climbing');
    await dialog.getByRole('button', { name: 'Save' }).click();
    await expect(dialog).toBeHidden();
    await expect(page.getByRole('heading', { name: 'Climbing' })).toBeVisible();
    await expect(page.getByText('No contacts in this circle yet.')).toBeVisible();

    await page.getByRole('combobox', { name: 'Add contacts' }).fill('Cleo');
    await page.getByRole('option', { name: 'Cleo Climber' }).click();
    await page.getByRole('button', { name: 'Add', exact: true }).click();
    const member = page.getByRole('link', { name: 'Cleo Climber' });
    await expect(member).toBeVisible();

    await page.getByRole('button', { name: 'Edit', exact: true }).click();
    dialog = page.getByRole('dialog');
    await dialog.getByRole('textbox', { name: 'Name' }).fill('Bouldering');
    await dialog.getByRole('button', { name: 'Save' }).click();
    await expect(page.getByRole('heading', { name: 'Bouldering' })).toBeVisible();

    // The contact itself is in the renamed circle too.
    await member.click();
    await expect(page.getByRole('heading', { name: 'Cleo Climber' })).toBeVisible();
    await expect(page.getByText('Bouldering', { exact: true })).toBeVisible();

    await page.goBack();
    await page.getByRole('button', { name: 'Delete', exact: true }).click();
    await acceptConfirm(page, /Delete the circle "Bouldering"/, 'Delete');
    await expect(page.getByText(/^No circles yet/)).toBeVisible();

    await page.goto('/contacts');
    await expect(page.getByRole('link', { name: 'Cleo Climber' })).toBeVisible();
  });
});
