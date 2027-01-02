import { test, expect } from './fixtures';

for (const route of ['/', '/contacts', '/contacts/duplicates', '/contacts/trash', '/circles', '/search?q=alice', '/notes', '/activities', '/settings', '/settings/contacts', '/settings/integrations', '/settings/import-export', '/network', '/users', '/backups']) {
  test(`route ${route} renders without page or CSP errors @015-US1`, async ({ page }) => {
    const problems: string[] = [];
    page.on('pageerror', (e) => problems.push('pageerror: ' + e.message));
    page.on('console', (m) => {
      // Answers 404 while no CardDAV connection is set up.
      const expected = m.location().url.endsWith('/api/v1/carddav/connection') && /status of 404/.test(m.text());
      if (m.type() === 'error' && !expected) problems.push(`console: ${m.text()} ${m.location().url}`);
    });
    await page.goto(route);
    await page.waitForLoadState('networkidle');
    await expect(page.locator('#root')).not.toBeEmpty();
    await expect(page.getByText(/something went wrong/i)).toHaveCount(0);
    expect(problems).toEqual([]);
  });
}
