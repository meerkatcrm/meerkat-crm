import { test, expect, LOGGED_OUT, signInAsNewUser, uniqueUser } from './fixtures';
import { API_BASE_URL } from './global-setup';

// http://fixtures/immich serves one Immich person, Ida Immich, with a face picture
// and a birthday, from e2e/fixture-server (see docker-compose.test.yml).
test.use({ storageState: LOGGED_OUT });

test.describe('Immich', () => {
  test('a sync links a contact to its person and brings the photo and the birthday @011-US5', async ({ page }) => {
    await signInAsNewUser(page, uniqueUser('e2e_immich'));
    const created = await page.request.post(`${API_BASE_URL}/contacts`, { data: { firstname: 'Ida', lastname: 'Immich' } });
    const contact = (await created.json()).contact;

    await page.goto('/settings/integrations');
    await page.getByRole('textbox', { name: 'Server URL' }).fill('http://fixtures/immich');
    await page.getByLabel(/^API key/).fill('e2e-key');
    await page.getByRole('button', { name: 'Connect', exact: true }).click();
    await expect(page.getByText('Connected to http://fixtures/immich.')).toBeVisible();

    await page.getByRole('button', { name: 'Sync now' }).click();
    await expect(page.getByText(/Contacts linked: 1 · Photos imported: 1 · Birthdays imported: 1/)).toBeVisible({ timeout: 15000 });

    await page.goto(`/contacts/${contact.ID}`);
    await expect(page.getByText(/02\.11\.1975|11\/02\/1975|1975-11-02/)).toBeVisible();
    await page.getByRole('button', { name: 'Immich person' }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog.getByText('Ida Immich')).toBeVisible();
    await expect(dialog.getByRole('link', { name: 'Open in Immich' })).toHaveAttribute(
      'href',
      'https://photos.example.com/people/00000000-0000-4000-8000-0000000000e2'
    );

    await dialog.getByRole('button', { name: 'Remove link' }).click();
    await page.getByRole('button', { name: 'Immich person' }).click();
    await expect(dialog.getByRole('button', { name: 'Ida Immich' })).toBeVisible();
  });

  test('an address that is not an Immich server is refused @011-US5', async ({ page }) => {
    await signInAsNewUser(page, uniqueUser('e2e_immich_bad'));

    await page.goto('/settings/integrations');
    await page.getByRole('textbox', { name: 'Server URL' }).fill('http://fixtures/missing');
    await page.getByLabel(/^API key/).fill('e2e-key');
    await page.getByRole('button', { name: 'Connect', exact: true }).click();

    await expect(page.getByRole('alert').filter({ hasText: 'not an Immich server' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Sync now' })).toHaveCount(0);
  });
});
