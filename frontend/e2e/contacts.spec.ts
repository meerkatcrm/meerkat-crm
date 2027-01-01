import { test, expect } from './fixtures';
import { waitForLoading, searchContact, createTestContact, deleteTestContact, acceptConfirm, LOGGED_OUT, signInAsNewUser, uniqueUser } from './fixtures';
import { API_BASE_URL } from './global-setup';

// Authenticated via the shared storageState (see playwright.config.ts) — no
// per-test login needed.
test.describe('Contacts', () => {
  test('should keep toolbar buttons intact on narrow or zoomed windows @015-US2', async ({ page }) => {
    await page.goto('/contacts');
    await waitForLoading(page);
    const buttons = [/find duplicates/i, /^import$/i, /add contact/i].map((name) =>
      page.getByRole('button', { name }),
    );

    // 1200 is a full-width window on a 1440 point display at 120% browser zoom.
    for (const width of [1200, 1024, 768]) {
      await page.setViewportSize({ width, height: 800 });
      for (const button of buttons) {
        const overflow = await button.evaluate((el) => el.scrollWidth - el.clientWidth);
        expect(overflow, `button overflow at ${width}px`).toBeLessThanOrEqual(0);
      }
      const pageOverflow = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      );
      expect(pageOverflow, `page overflow at ${width}px`).toBeLessThanOrEqual(0);
    }
  });

  test('should find seeded contacts via search @003-US2', async ({ page }) => {
    await page.goto('/contacts');
    await waitForLoading(page);

    await searchContact(page, 'Alice');
    await expect(page.getByRole('link', { name: /Alice Johnson/ })).toBeVisible();

    await searchContact(page, 'Bob');
    await expect(page.getByRole('link', { name: /Bob Smith/ })).toBeVisible();
  });

  test('should navigate to contact detail @003-US2', async ({ page }) => {
    await page.goto('/contacts');
    await waitForLoading(page);

    await searchContact(page, 'Alice');
    await page.getByRole('link', { name: /Alice Johnson/ }).click();

    await expect(page).toHaveURL(/\/contacts\/\d+/);
    await expect(page.getByText('alice@example.com')).toBeVisible();
  });

  test('should create a new contact @003-US1', async ({ page }) => {
    // Unique name per run so repeated runs don't accumulate duplicates.
    const firstname = `E2EFixture${Date.now()}`;
    const lastname = 'Contact';

    await page.goto('/contacts');
    await page.getByRole('button', { name: /add/i }).click();
    await expect(page.getByRole('dialog')).toBeVisible();

    await page.getByLabel(/first.*name/i).fill(firstname);
    await page.getByLabel(/last.*name/i).fill(lastname);
    await page.getByRole('button', { name: /create/i }).click();

    // Lands on the new contact's detail page.
    await expect(page).toHaveURL(/\/contacts\/\d+/);
    await expect(page.getByRole('heading', { name: `${firstname} ${lastname}` })).toBeVisible();

    // Clean up so runs stay idempotent.
    const contactId = page.url().match(/\/contacts\/(\d+)/)?.[1];
    if (contactId) {
      await deleteTestContact(page.request, contactId);
    }
  });

  test('should edit a contact name @003-US3', async ({ page }) => {
    const contact = await createTestContact(page.request, { lastname: 'Before' });

    try {
      await page.goto(`/contacts/${contact.ID}`);
      await expect(page.getByRole('heading', { name: `${contact.firstname} Before` })).toBeVisible();

      // Enter profile edit mode via the (hover-revealed) pencil next to the
      // name. Use the .edit-icon class — MUI strips icon data-testids from
      // production builds, but className survives. The name pencil is first.
      await page.locator('.edit-icon').first().click();

      const lastName = page.getByLabel('Last Name', { exact: true });
      await lastName.fill('After');
      await page.getByRole('button', { name: 'Save', exact: true }).click();

      await expect(page.getByRole('heading', { name: `${contact.firstname} After` })).toBeVisible();
    } finally {
      await deleteTestContact(page.request, contact.ID);
    }
  });

  // Guards commit 348a46f: a column the detail page doesn't read comes back as a
  // zero value, overwrites local state, and the next save persists the wipe.
  test('should keep deceased status when a later save edits another field @003-US3', async ({ page }) => {
    const contact = await createTestContact(page.request, {
      lastname: 'Before',
      is_deceased: true,
      deceased_date: '2020-01-15',
    });

    try {
      await page.goto(`/contacts/${contact.ID}`);
      await expect(page.getByRole('heading', { name: `${contact.firstname} Before` })).toBeVisible();

      await page.locator('.edit-icon').first().click();
      await page.getByLabel('Last Name', { exact: true }).fill('After');
      const saved = page.waitForResponse(
        (response) =>
          response.request().method() === 'PUT' && response.url().endsWith(`/contacts/${contact.ID}`)
      );
      await page.getByRole('button', { name: 'Save', exact: true }).click();
      expect((await saved).ok()).toBeTruthy();

      await page.reload();
      await expect(page.getByRole('heading', { name: `${contact.firstname} After` })).toBeVisible();

      const stored = await (await page.request.get(`${API_BASE_URL}/contacts/${contact.ID}`)).json();
      expect(stored.is_deceased).toBe(true);
      expect(stored.deceased_date).toBe('2020-01-15');
    } finally {
      await deleteTestContact(page.request, contact.ID);
    }
  });

  test('should delete a contact from the detail page @003-US4', async ({ page }) => {
    const contact = await createTestContact(page.request, { lastname: 'ToDelete' });

    await page.goto(`/contacts/${contact.ID}`);
    await expect(page.getByRole('heading', { name: `${contact.firstname} ToDelete` })).toBeVisible();

    // The delete button only appears inside profile edit mode (entered via the
    // name pencil). The delete button itself has a title, so it's role-addressable.
    await page.locator('.edit-icon').first().click();
    await page.getByRole('button', { name: /delete contact/i }).click();
    await acceptConfirm(page, /are you sure you want to delete/i, 'Delete');

    // Redirects back to the list, and the contact is gone.
    await expect(page).toHaveURL(/\/contacts$/);

    const lookup = await page.request.get(`${API_BASE_URL}/contacts/${contact.ID}`);
    expect(lookup.status()).toBe(404);
  });

  test('should keep circle filters on reload and bulk edit the matches @003-US8 @003-US9', async ({ page }) => {
    // Circles of its own, so the parallel tests' contacts stay out of the results.
    const run = Date.now();
    const [first, second, added] = ['A', 'B', 'C'].map((letter) => `E2E ${letter} ${run}`);
    const make = (suffix: string, circles: string[]) =>
      createTestContact(page.request, { firstname: `E2EFixture${run}${suffix}`, circles });
    const contacts = [
      await make('Both1', [first, second]),
      await make('Both2', [first, second]),
      await make('One', [first]),
    ];
    const name = (i: number) => page.getByRole('link', { name: `${contacts[i].firstname} Temp` });

    try {
      await page.goto('/contacts');
      const filter = page.getByRole('combobox', { name: 'Filter by Circle' });
      await filter.click();
      for (const circle of [first, second]) {
        await page.getByRole('option', { name: circle }).click();
      }
      await filter.press('Escape');
      await expect(name(2)).toBeVisible();

      const all = page.getByRole('button', { name: 'All', exact: true });
      await all.click();
      await expect(name(2)).toBeHidden();

      const expectFilters = async () => {
        await expect(all).toHaveAttribute('aria-pressed', 'true');
        await expect(name(0)).toBeVisible();
        await expect(name(1)).toBeVisible();
        await expect(name(2)).toBeHidden();
        const params = new URL(page.url()).searchParams;
        expect(params.getAll('circle')).toEqual([first, second]);
        expect(params.get('match')).toBe('all');
      };
      await page.reload();
      await expectFilters();

      await page.getByRole('checkbox', { name: `${contacts[0].firstname} Temp` }).check();
      await page.getByRole('button', { name: 'Select all 2' }).click();
      await page.getByRole('button', { name: 'Edit selected' }).click();
      const dialog = page.getByRole('dialog');
      await dialog.getByRole('combobox', { name: 'Add to circles' }).fill(added);
      await dialog.getByRole('button', { name: /apply/i }).click();
      await expect(dialog).toBeHidden();

      for (const [i, contact] of contacts.entries()) {
        const stored = await (await page.request.get(`${API_BASE_URL}/contacts/${contact.ID}`)).json();
        expect(stored.circles.includes(added), contact.firstname).toBe(i < 2);
      }
      await page.reload();
      await expectFilters();
    } finally {
      for (const contact of contacts) await deleteTestContact(page.request, contact.ID);
    }
  });
});

test.describe('Archive', () => {
  test.use({ storageState: LOGGED_OUT });

  test('an archived contact leaves the list, and can be brought back @003-US7', async ({ page }) => {
    await signInAsNewUser(page, uniqueUser('e2e_archive'));
    await createTestContact(page.request, { firstname: 'Archie', lastname: 'Ved' });
    await createTestContact(page.request, { firstname: 'Stay', lastname: 'Here' });
    const archie = page.getByRole('link', { name: 'Archie Ved' });

    await page.goto('/contacts');
    await archie.click();
    await page.getByRole('button', { name: 'Archive', exact: true }).click();
    await acceptConfirm(page, /archive this contact/i, 'Archive');
    await expect(page.getByText('Archived', { exact: true })).toBeVisible();

    await page.goto('/contacts');
    await expect(page.getByRole('link', { name: 'Stay Here' })).toBeVisible();
    await expect(archie).toBeHidden();
    await page.getByLabel('Show archived').click();
    await archie.click();
    await page.getByRole('button', { name: 'Unarchive' }).click();
    await expect(page.getByText('Archived', { exact: true })).toBeHidden();

    await page.goto('/contacts');
    await expect(archie).toBeVisible();
  });
});
