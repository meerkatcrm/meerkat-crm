import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { I18nextProvider } from 'react-i18next';
import i18n from './i18n/config';
import { DateFormatProvider } from './DateFormatProvider';
import SearchPage from './SearchPage';

const api = vi.hoisted(() => ({ search: vi.fn() }));
vi.mock('./api/search', async (original) => ({ ...(await original<typeof import('./api/search')>()), ...api }));

const note = (id: number, contactId: number | null = null) => ({
  id,
  contact_id: contactId,
  contact_name: contactId ? 'Zoë Müller' : '',
  date: '2026-03-04T00:00:00Z',
  snippet: [{ text: `note ${id} about `, match: false }, { text: 'tea', match: true }],
});
const overview = {
  contacts: { total: 1, items: [{ id: 4, name: [{ text: 'Tea', match: true }, { text: 'gan', match: false }], detail: null, detail_field: '', detail_name: '', archived: true }] },
  notes: { total: 40, items: [note(1, 4), note(2)] },
  activities: { total: 0, items: [] },
};

beforeEach(() => {
  i18n.changeLanguage('en');
  window.localStorage.setItem('dateFormat', 'eu');
  api.search.mockResolvedValue(overview);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function renderPage(path: string) {
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <MemoryRouter initialEntries={[path]}>
          <SearchPage />
        </MemoryRouter>
      </DateFormatProvider>
    </I18nextProvider>
  );
}

const href = (text: string) => screen.getByText(text, { exact: false }).closest('a')?.getAttribute('href');

test('shows the first results of every group that has some', async () => {
  renderPage('/search?q=tea');

  expect(await screen.findByRole('heading', { name: 'Notes (40)' })).toBeTruthy();
  expect(api.search).toHaveBeenCalledWith('tea', { limit: 10 });
  expect(screen.getByRole('heading', { name: 'Search results for “tea”' })).toBeTruthy();
  expect(screen.getByRole('heading', { name: 'Contacts (1)' })).toBeTruthy();
  expect(screen.queryByRole('heading', { name: /Activities/ })).toBeNull();
  expect(screen.getByText('Archived')).toBeTruthy();
  expect(href('gan')).toBe('/contacts/4');
  expect(href('note 1')).toBe('/contacts/4');
  expect(href('note 2')).toBe('/notes?search=tea');
  expect(href('Show all 40')).toBe('/search?q=tea&tab=notes');
});

test('says which field of a contact matched', async () => {
  const contact = (id: number, field: string, name: string) => ({
    id,
    name: [{ text: `Contact ${id}`, match: false }],
    detail: [{ text: 'tea', match: true }],
    detail_field: field,
    detail_name: name,
    archived: false,
  });
  api.search.mockResolvedValue({
    contacts: { total: 4, items: [contact(1, 'organization', ''), contact(2, 'custom_field', 'Likes'), contact(3, 'emails', ''), contact(4, 'circles', '')] },
  });
  renderPage('/search?q=tea&tab=contacts');

  const row = async (id: number) => (await screen.findByText(`Contact ${id}`)).closest('li')?.textContent;
  expect(await row(1)).toBe('Contact 1Organization: tea');
  expect(await row(2)).toBe('Contact 2Likes: tea');
  expect(await row(3)).toBe('Contact 3tea');
  expect(await row(4)).toBe('Contact 4Circles: tea');
});

test('one group is paged', async () => {
  api.search.mockResolvedValue({ notes: { total: 40, items: [note(26)] } });
  renderPage('/search?q=tea&tab=notes&page=2');

  expect(await screen.findByText('note 26', { exact: false })).toBeTruthy();
  expect(api.search).toHaveBeenCalledWith('tea', { type: 'notes', limit: 25, page: 2 });
  expect(href('All results')).toBe('/search?q=tea');
  fireEvent.click(screen.getByRole('button', { name: 'Go to page 1' }));
  expect(api.search).toHaveBeenLastCalledWith('tea', { type: 'notes', limit: 25, page: 1 });
});

test('says when nothing was found, and when the term is too short', async () => {
  api.search.mockResolvedValue({ contacts: { total: 0, items: [] }, notes: { total: 0, items: [] }, activities: { total: 0, items: [] } });
  renderPage('/search?q=xyz');
  expect(await screen.findByText('No results for “xyz”')).toBeTruthy();

  cleanup();
  renderPage('/search?q=x');
  expect(screen.getByText('Type at least 2 characters to search.')).toBeTruthy();
  expect(api.search).toHaveBeenCalledTimes(1);
});

test('a failed search can be tried again', async () => {
  api.search.mockRejectedValueOnce(new Error('Server is down')).mockResolvedValue(overview);
  renderPage('/search?q=tea');

  fireEvent.click(await screen.findByRole('button', { name: 'Try Again' }));
  expect(await screen.findByRole('heading', { name: 'Notes (40)' })).toBeTruthy();
});

test('a gift shows its kind, date and contacts, and opens its first contact', async () => {
  api.search.mockResolvedValue({
    gifts: {
      total: 1,
      items: [
        {
          id: 6,
          title: [{ text: 'Tea', match: true }, { text: 'pot', match: false }],
          status: 'idea',
          date: '',
          snippet: [{ text: 'from the ', match: false }, { text: 'tea', match: true }, { text: ' shop', match: false }],
          contacts: [{ id: 4, name: 'Zoë Müller' }],
        },
      ],
    },
  });
  renderPage('/search?q=tea&tab=gifts');

  expect(await screen.findByRole('heading', { name: 'Gifts (1)' })).toBeTruthy();
  expect(api.search).toHaveBeenCalledWith('tea', { type: 'gifts', limit: 25, page: 1 });
  expect(href('pot')).toBe('/contacts/4');
  expect(screen.getByText('pot', { exact: false }).closest('li')?.textContent).toContain('Idea · Zoë Müller · from the tea shop');
});
