import { lazy, Suspense } from 'react';
import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { act, render, screen, fireEvent, cleanup } from '@testing-library/react';
import { Link, MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import HeaderSearch from './HeaderSearch';

const api = vi.hoisted(() => ({ search: vi.fn() }));
vi.mock('../api/search', async (original) => ({ ...(await original<typeof import('../api/search')>()), ...api }));

const results = {
  contacts: { total: 7, items: [{ id: 4, name: [{ text: 'Zoë', match: true }, { text: ' Müller', match: false }], detail: null, detail_field: '', detail_name: '', archived: false }] },
  notes: {
    total: 2,
    items: [
      { id: 8, contact_id: 4, contact_name: 'Zoë Müller', date: '2026-03-04T00:00:00Z', snippet: [{ text: 'Zoe', match: true }, { text: ' likes tea', match: false }] },
      { id: 9, contact_id: null, contact_name: '', date: '2026-03-05T00:00:00Z', snippet: [{ text: 'Journal about ', match: false }, { text: 'Zoe', match: true }] },
    ],
  },
  activities: { total: 1, items: [{ id: 3, title: [{ text: 'Dinner', match: false }], date: '2026-03-06T00:00:00Z', snippet: [{ text: 'At ', match: false }, { text: 'Zoe', match: true }], contacts: ['Zoë Müller'] }] },
  gifts: { total: 1, items: [{ id: 6, title: [{ text: 'Zoe', match: true }, { text: 'trope', match: false }], status: 'given', date: '2025-12-24', snippet: null, contacts: [{ id: 4, name: 'Zoë Müller' }, { id: 5, name: 'Ben' }] }] },
};
const nothing = { contacts: { total: 0, items: [] }, notes: { total: 0, items: [] }, activities: { total: 0, items: [] } };

beforeEach(() => {
  i18n.changeLanguage('en');
  window.localStorage.setItem('dateFormat', 'eu');
  api.search.mockResolvedValue(results);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function Where() {
  const location = useLocation();
  return <div data-testid="where">{location.pathname + location.search}</div>;
}

function renderSearch(searchPage = <Where />) {
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <MemoryRouter>
          <HeaderSearch />
          <Link to="/notes">Elsewhere</Link>
          {/* On the page already, so a navigation waits for the next page instead of showing a fallback */}
          <Suspense>
            <Routes>
              <Route path="/search" element={searchPage} />
              <Route path="*" element={<Where />} />
            </Routes>
          </Suspense>
        </MemoryRouter>
      </DateFormatProvider>
    </I18nextProvider>
  );
  return screen.getByPlaceholderText('Search contacts, notes, activities') as HTMLInputElement;
}

const type = (input: HTMLInputElement, value: string) => {
  fireEvent.change(input, { target: { value } });
};
const where = () => screen.getByTestId('where').textContent;

test('typing lists contacts, notes and activities in groups with their totals', async () => {
  const input = renderSearch();
  type(input, 'zoe');

  expect(await screen.findByText('Contacts (7)')).toBeTruthy();
  expect(api.search).toHaveBeenCalledWith('zoe', { limit: 5 });
  expect(screen.getByText('Notes (2)')).toBeTruthy();
  expect(screen.getByText('Activities (1)')).toBeTruthy();
  expect(screen.getByText('Gifts (1)')).toBeTruthy();
  const gift = screen.getByText('trope', { exact: false }).closest('li') as HTMLElement;
  expect(gift.textContent).toContain('Given · 24.12.2025 · Zoë Müller, Ben');
  expect(screen.getAllByText('Zoë', { selector: 'mark' })).toHaveLength(1);
  const note = screen.getByText('likes tea', { exact: false }).closest('li') as HTMLElement;
  expect(note.textContent).toContain('04.03.2026 · Zoë Müller');
  expect(screen.getByText('Show all results for “zoe”')).toBeTruthy();
});

test('a single character is not searched', async () => {
  const input = renderSearch();
  type(input, 'z');
  await new Promise((resolve) => setTimeout(resolve, 400));
  expect(api.search).not.toHaveBeenCalled();
});

test.each([
  ['the contact', 0, '/contacts/4'],
  ['a note of a contact', 1, '/contacts/4'],
  ['a note without a contact', 2, '/notes?search=zoe'],
  ['the activity', 3, '/activities?search=zoe'],
  ['the gift', 4, '/contacts/4'],
  ['the last line', 5, '/search?q=zoe'],
])('choosing %s opens its page and empties the box', async (_, index, path) => {
  const input = renderSearch();
  type(input, 'zoe');
  fireEvent.click((await screen.findAllByRole('option'))[index]);

  expect(where()).toBe(path);
  expect(input.value).toBe('');
});

test('Enter opens the page of all results', async () => {
  const input = renderSearch();
  type(input, ' zoe müller ');
  fireEvent.keyDown(input, { key: 'Enter' });

  expect(where()).toBe('/search?q=zoe+m%C3%BCller');
});

test('text typed while the results page still loads is kept', async () => {
  let loaded: (page: { default: typeof Where }) => void = () => {};
  const SlowPage = lazy(() => new Promise<{ default: typeof Where }>((resolve) => (loaded = resolve)));
  const input = renderSearch(<SlowPage />);
  type(input, 'zoe');
  fireEvent.keyDown(input, { key: 'Enter' });
  type(input, 'ben');
  await act(async () => loaded({ default: Where }));

  expect(where()).toBe('/search?q=zoe');
  expect(input.value).toBe('ben');
});

test('leaving the page by a link empties the box, also after a search for the same text', () => {
  const input = renderSearch();
  for (let i = 0; i < 2; i++) {
    type(input, 'zoe');
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(where()).toBe('/search?q=zoe');
  }
  type(input, 'ben');
  fireEvent.click(screen.getByText('Elsewhere'));

  expect(where()).toBe('/notes');
  expect(input.value).toBe('');
});

test('says when nothing was found', async () => {
  api.search.mockResolvedValue(nothing);
  const input = renderSearch();
  type(input, 'xyz');

  const none = await screen.findByText('No results for “xyz”');
  expect(none.closest('li')?.getAttribute('aria-disabled')).toBe('true');
  expect(screen.queryByText('Show all results', { exact: false })).toBeNull();
});
