import { test, expect } from './fixtures';
import { createTestContact, deleteTestContact, acceptConfirm, solidPng } from './fixtures';
import { API_BASE_URL } from './global-setup';

// Notes and activities both render in the contact's Timeline tab. Each test
// uses a throwaway contact and cleans it up (which cascades the note/activity).
test.describe('Timeline', () => {
  test('should add a note to a contact @005-US1', async ({ page }) => {
    const contact = await createTestContact(page.request);
    const noteContent = `E2E note ${Date.now()}`;

    try {
      await page.goto(`/contacts/${contact.ID}`);

      // Timeline is the default tab.
      await page.getByRole('button', { name: /add note/i }).click();
      const dialog = page.getByRole('dialog');
      await expect(dialog).toBeVisible();

      await dialog.getByLabel(/content/i).fill(noteContent);
      await dialog.getByRole('button', { name: /^save$/i }).click();

      await expect(dialog).toBeHidden();
      await expect(page.getByText(noteContent)).toBeVisible();

      await page.reload();
      await expect(page.getByText(noteContent)).toBeVisible();
    } finally {
      await deleteTestContact(page.request, contact.ID);
    }
  });

  test('should add an activity to a contact @005-US2', async ({ page }) => {
    const contact = await createTestContact(page.request);
    const activityTitle = `E2E activity ${Date.now()}`;

    try {
      await page.goto(`/contacts/${contact.ID}`);

      await page.getByRole('button', { name: /add activity/i }).click();
      const dialog = page.getByRole('dialog');
      await expect(dialog).toBeVisible();

      await dialog.getByRole('textbox', { name: 'Title', exact: true }).fill(activityTitle);
      await dialog.getByRole('button', { name: /^save$/i }).click();

      await expect(dialog).toBeHidden();
      await expect(page.getByText(activityTitle)).toBeVisible();

      await page.reload();
      await expect(page.getByText(activityTitle)).toBeVisible();
    } finally {
      await deleteTestContact(page.request, contact.ID);
    }
  });

  test('should add a contact to several existing activities @005-US2', async ({ page }) => {
    const host = await createTestContact(page.request);
    const guest = await createTestContact(page.request);
    const stamp = Date.now();
    const titles = [`E2E dinner ${stamp}`, `E2E trip ${stamp}`];

    try {
      for (const title of titles) {
        const created = await page.request.post(`${API_BASE_URL}/activities`, {
          data: { title, date: '2026-07-10T00:00:00Z', end_date: '2026-07-14T00:00:00Z', contact_ids: [host.ID] },
        });
        expect(created.ok()).toBeTruthy();
      }

      await page.goto(`/contacts/${guest.ID}`);
      await page.getByRole('button', { name: /add activity/i }).click();
      const dialog = page.getByRole('dialog');
      await dialog.getByRole('button', { name: 'Existing activities' }).click();
      const picker = dialog.getByRole('combobox', { name: 'Activities' });
      for (const title of titles) {
        await picker.fill(title);
        await page.getByRole('option', { name: title }).click();
      }
      await dialog.getByRole('button', { name: 'Add', exact: true }).click();
      await expect(dialog).toBeHidden();

      // The activity keeps its dates and the contact who was there first.
      await page.reload();
      for (const title of titles) {
        const item = page.getByRole('listitem').filter({ hasText: title });
        await expect(item).toContainText('10.–14.07.2026');
        await expect(item).toContainText(host.firstname);
      }
    } finally {
      await deleteTestContact(page.request, host.ID);
      await deleteTestContact(page.request, guest.ID);
    }
  });

  test('should keep several images on a note, in order @005-US3', async ({ page }) => {
    const contact = await createTestContact(page.request);
    const content = `E2E photos ${Date.now()}`;
    const image = async (name: string, color: string) => ({ name, mimeType: 'image/png', buffer: await solidPng(page, color) });

    try {
      await page.goto(`/contacts/${contact.ID}`);
      await page.getByRole('button', { name: /add note/i }).click();
      let dialog = page.getByRole('dialog');
      await dialog.getByLabel(/content/i).fill(content);
      await dialog.locator('input[type="file"]').setInputFiles([await image('a.png', '#a00'), await image('b.png', '#0a0')]);
      await expect(dialog.getByRole('button', { name: /^Image \d$/ })).toHaveCount(2);
      await dialog.getByRole('button', { name: /^save$/i }).click();
      await expect(dialog).toBeHidden();

      const item = page.getByRole('listitem').filter({ hasText: content });
      const thumbnails = item.getByRole('button', { name: /^Image \d$/ });
      const srcs = () => thumbnails.locator('img').evaluateAll((all) => all.map((img) => img.getAttribute('src')));
      await expect(thumbnails).toHaveCount(2);
      const [first, second] = await srcs();

      // Swap the two and put a third in front of them.
      await item.getByRole('button', { name: 'Edit' }).click({ force: true });
      dialog = page.getByRole('dialog');
      await dialog.locator('input[type="file"]').setInputFiles([await image('c.png', '#00a')]);
      await dialog.getByRole('button', { name: 'Move image 2 forward' }).click();
      await dialog.getByRole('button', { name: 'Move image 3 forward' }).click();
      await dialog.getByRole('button', { name: 'Move image 2 forward' }).click();
      await dialog.getByRole('button', { name: /^save$/i }).click();
      await expect(dialog).toBeHidden();
      await page.reload();
      await expect(thumbnails).toHaveCount(3);
      expect((await srcs()).slice(1)).toEqual([second, first]);

      await thumbnails.first().click();
      const viewer = page.getByRole('dialog', { name: 'Image viewer' });
      await page.keyboard.press('ArrowRight');
      await expect(viewer.getByText('2 / 3')).toBeVisible();
      const shown = viewer.getByRole('img', { name: 'Image 2' });
      await expect.poll(() => shown.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(400);
      await page.keyboard.press('Escape');
      await expect(viewer).toBeHidden();

      await item.getByRole('button', { name: 'Edit' }).click({ force: true });
      await dialog.getByRole('button', { name: 'Remove image 1' }).click();
      await dialog.getByRole('button', { name: /^save$/i }).click();
      await expect(dialog).toBeHidden();
      await expect(thumbnails).toHaveCount(2);
      expect(await srcs()).toEqual([second, first]);
    } finally {
      await deleteTestContact(page.request, contact.ID);
    }
  });

  test('should edit and delete a note from the timeline @005-US1', async ({ page }) => {
    const contact = await createTestContact(page.request);
    const content = `E2E timeline note ${Date.now()}`;
    const created = await page.request.post(`${API_BASE_URL}/contacts/${contact.ID}/notes`, {
      data: { content, date: new Date().toISOString() },
    });
    expect(created.ok(), `create failed: ${created.status()} ${await created.text()}`).toBeTruthy();

    try {
      await page.goto(`/contacts/${contact.ID}`);
      await page.getByRole('listitem').filter({ hasText: content }).getByRole('button', { name: 'Edit' }).click({ force: true });
      const dialog = page.getByRole('dialog');
      await dialog.getByLabel(/content/i).fill(`${content} edited`);
      await dialog.getByRole('button', { name: /^save$/i }).click();
      await expect(dialog).toBeHidden();

      await page.reload();
      await expect(page.getByText(`${content} edited`)).toBeVisible();

      await page.getByRole('listitem').filter({ hasText: content }).getByRole('button', { name: 'Edit' }).click({ force: true });
      await page.getByRole('dialog').getByRole('button', { name: 'Delete' }).click();
      await acceptConfirm(page, /delete this item/i, 'Delete');
      await expect(page.getByText(content)).toHaveCount(0);

      await page.reload();
      await expect(page.getByRole('tab', { name: /reminders/i })).toBeVisible();
      await expect(page.getByText(content)).toHaveCount(0);
    } finally {
      await deleteTestContact(page.request, contact.ID);
    }
  });

  test('should edit and delete an activity from the timeline @005-US2', async ({ page }) => {
    const contact = await createTestContact(page.request);
    const title = `E2E timeline activity ${Date.now()}`;
    const created = await page.request.post(`${API_BASE_URL}/activities`, {
      data: { title, date: new Date().toISOString(), contact_ids: [contact.ID] },
    });
    expect(created.ok(), `create failed: ${created.status()} ${await created.text()}`).toBeTruthy();

    try {
      await page.goto(`/contacts/${contact.ID}`);
      await page.getByRole('listitem').filter({ hasText: title }).getByRole('button', { name: 'Edit' }).click({ force: true });
      const dialog = page.getByRole('dialog');
      await dialog.getByRole('textbox', { name: 'Title', exact: true }).fill(`${title} edited`);
      await dialog.getByRole('button', { name: /^save$/i }).click();
      await expect(dialog).toBeHidden();

      await page.reload();
      await expect(page.getByText(`${title} edited`)).toBeVisible();

      await page.getByRole('listitem').filter({ hasText: title }).getByRole('button', { name: 'Edit' }).click({ force: true });
      await page.getByRole('dialog').getByRole('button', { name: 'Delete' }).click();
      await acceptConfirm(page, /delete this item/i, 'Delete');
      await expect(page.getByText(title)).toHaveCount(0);

      await page.reload();
      await expect(page.getByRole('tab', { name: /reminders/i })).toBeVisible();
      await expect(page.getByText(title)).toHaveCount(0);
    } finally {
      await deleteTestContact(page.request, contact.ID);
    }
  });
});
