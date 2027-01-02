import { test, expect, createTestContact, deleteTestContact, acceptConfirm, solidPng } from './fixtures';
import { API_BASE_URL } from './global-setup';

test.describe('Profile photo', () => {
  test('an uploaded photo is still shown after a reload @003-US10', async ({ page }) => {
    const contact = await createTestContact(page.request);

    try {
      await page.goto(`/contacts/${contact.ID}`);
      await page.getByRole('button', { name: 'Upload Profile Picture' }).click({ force: true });
      const dialog = page.getByRole('dialog');
      await dialog
        .locator('input[type="file"]')
        .setInputFiles({ name: 'photo.png', mimeType: 'image/png', buffer: await solidPng(page) });
      const uploaded = page.waitForResponse(
        (r) => r.request().method() === 'PUT' && r.url().endsWith(`/contacts/${contact.ID}/profile_image`)
      );
      await dialog.getByRole('button', { name: 'Save', exact: true }).click();
      expect((await uploaded).ok()).toBeTruthy();
      await expect(dialog).toBeHidden();

      await page.reload();
      const avatar = page.getByRole('img', { name: contact.firstname, exact: false }).first();
      await expect(avatar).toBeVisible();
      await expect.poll(() => avatar.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);

      const stored = await page.request.get(`${API_BASE_URL}/contacts/${contact.ID}/profile_picture`);
      expect(stored.status()).toBe(200);
      expect(stored.headers()['content-type']).toMatch(/^image\//);
    } finally {
      await deleteTestContact(page.request, contact.ID);
    }
  });

  test('a contact has several photos, one of them the profile picture @003-US10', async ({ page }) => {
    const contact = await createTestContact(page.request);
    const image = async (color: string) => ({ name: 'p.png', mimeType: 'image/png', buffer: await solidPng(page, color) });

    try {
      const note = await page.request.post(`${API_BASE_URL}/contacts/${contact.ID}/notes`, {
        data: { content: 'At the lake', date: '2026-05-02T00:00:00Z', contact_id: contact.ID },
      });
      const { note: created } = await note.json();
      const added = await page.request.post(`${API_BASE_URL}/notes/${created.ID}/images`, { multipart: { image: await image('#00a') } });
      expect(added.ok()).toBeTruthy();

      await page.goto(`/contacts/${contact.ID}`);
      await page.getByRole('tab', { name: 'Photos' }).click();
      await expect(page.getByRole('button', { name: /^At the lake/ })).toBeVisible();
      await page.locator('input[type="file"]').setInputFiles([await image('#a00'), await image('#0a0')]);
      const photos = page.getByRole('button', { name: /^Image \d$/ });
      await expect(photos).toHaveCount(2);

      await page.getByRole('button', { name: 'Use as profile picture (2)' }).click();
      const dialog = page.getByRole('dialog');
      await expect(dialog.getByRole('slider', { name: 'Zoom' })).toBeVisible();
      await dialog.getByRole('button', { name: 'Save', exact: true }).click();
      await expect(dialog).toBeHidden();
      await expect(page.getByRole('button', { name: /^Profile picture.*\(2\)$/ })).toBeVisible();
      const avatar = page.getByRole('img', { name: contact.firstname, exact: false }).first();
      await expect.poll(() => avatar.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(400);

      await page.getByRole('button', { name: 'Remove image 2' }).click();
      await acceptConfirm(page, 'It is the profile picture', 'Delete');
      await expect(photos).toHaveCount(1);
      await expect(avatar).toHaveCount(0);
      await page.reload();
      await page.getByRole('tab', { name: 'Photos' }).click();
      await expect(photos).toHaveCount(1);
    } finally {
      await deleteTestContact(page.request, contact.ID);
    }
  });
});
