import { test, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, cleanup, within, fireEvent, waitFor, act } from '@testing-library/react';
import { MemoryRouter, Routes, Route, Link, useLocation, useNavigate, useNavigationType } from 'react-router-dom';
import { SnackbarProvider } from './context/SnackbarContext';
import { getCircles, getContacts } from './api/contacts';
import './i18n/config';
import ContactsPage from './ContactsPage';
import { useContacts } from './hooks/useContacts';
import { DateFormatProvider } from './DateFormatProvider';

vi.mock('./hooks/useContacts', () => ({
  useContacts: vi.fn(() => ({ contacts: [], total: 0, settled: true, loading: false, error: null, refetch: vi.fn() })),
}));
vi.mock('./api/contacts', () => ({ getCircles: vi.fn(async () => []), getContacts: vi.fn() }));
vi.mock('./api/circles', () => ({ getCircleDetails: vi.fn(async () => []) }));
vi.mock('./api/admin', () => ({ getCurrentUser: vi.fn(async () => ({})) }));
vi.mock('./components/AddContactDialog', () => ({ default: () => null }));
vi.mock('./components/ImportContactsDialog', () => ({ default: () => null }));
vi.mock('./components/BulkEditContactsDialog', () => ({
  default: ({ open, contactIds, onComplete }: { open: boolean; contactIds: number[]; onComplete: (n: number, kept: number) => void }) =>
    open ? (
      <div data-testid="bulk-dialog">
        {[...contactIds].sort((a, b) => a - b).join(',')}
        <button onClick={() => onComplete(2, 0)}>finish-2</button>
        <button onClick={() => onComplete(1, 1)}>finish-1-kept-1</button>
        <button onClick={() => onComplete(0, 2)}>finish-0</button>
      </div>
    ) : null,
}));

const lastParams = () => vi.mocked(useContacts).mock.calls.at(-1)![0];

function renderAt(url: string) {
  render(
    <DateFormatProvider><SnackbarProvider>
      <MemoryRouter initialEntries={[url]}>
        <ContactsPage />
      </MemoryRouter>
    </SnackbarProvider></DateFormatProvider>,
  );
}

beforeEach(() => localStorage.setItem('contacts-sort-option', 'firstname-asc'));
afterEach(() => {
  cleanup();
  localStorage.clear();
  vi.mocked(useContacts).mockReset();
  vi.mocked(getContacts).mockReset();
});

test('without a search the remembered sort is used and Best match is not offered', () => {
  renderAt('/contacts');
  expect(lastParams()).toMatchObject({ sort: 'firstname', order: 'asc' });
  fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Sort by' }));
  expect(within(screen.getByRole('listbox')).queryByText('Best match')).not.toBeInTheDocument();
});

test('a search asks the server for its ranking, and another order can still be picked', () => {
  renderAt('/contacts?search=zoe');
  expect(screen.getByRole('combobox', { name: 'Sort by' })).toHaveTextContent('Best match');
  expect(lastParams()).toMatchObject({ search: 'zoe', sort: undefined, order: undefined });

  fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Sort by' }));
  fireEvent.click(within(screen.getByRole('listbox')).getByText('First name Z-A'));
  expect(lastParams()).toMatchObject({ sort: 'firstname', order: 'desc' });
  expect(localStorage.getItem('contacts-sort-option')).toBe('firstname-asc');
});

test('a new search starts at Best match again', () => {
  render(
    <DateFormatProvider><SnackbarProvider>
    <MemoryRouter initialEntries={['/contacts?search=zoe']}>
      <Routes>
        <Route
          path="/contacts"
          element={
            <>
              <ContactsPage />
              <Link to="/contacts?search=ann">next</Link>
              <Link to="/contacts?search=zoe">back</Link>
            </>
          }
        />
      </Routes>
    </MemoryRouter>
    </SnackbarProvider></DateFormatProvider>,
  );
  fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Sort by' }));
  fireEvent.click(within(screen.getByRole('listbox')).getByText('First name Z-A'));
  expect(lastParams()).toMatchObject({ sort: 'firstname', order: 'desc' });

  fireEvent.click(screen.getByText('next'));
  expect(lastParams()).toMatchObject({ search: 'ann', sort: undefined, order: undefined });
  expect(screen.getByRole('combobox', { name: 'Sort by' })).toHaveTextContent('Best match');

  fireEvent.click(screen.getByText('back'));
  expect(lastParams()).toMatchObject({ search: 'zoe', sort: undefined, order: undefined });
});

const contact = (ID: number, firstname: string) => ({ ID, firstname, lastname: '', circles: [] });
const tick = (name: string) => fireEvent.click(screen.getByRole('checkbox', { name }));

function mockList(contacts: ReturnType<typeof contact>[], total = contacts.length) {
  vi.mocked(useContacts).mockReturnValue({ contacts, total, settled: true, loading: false, error: null, refetch: vi.fn() } as never);
}

test('the avatar selects a contact, the selection bar appears and the selection can be edited', () => {
  mockList([contact(1, 'Ann'), contact(2, 'Bob'), contact(3, 'Cy')]);
  renderAt('/contacts');
  expect(screen.queryByRole('button', { name: 'Select' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Edit selected' })).not.toBeInTheDocument();

  tick('Ann');
  tick('Cy');
  expect(screen.getByText('2 selected')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Ann' })).toBeInTheDocument();

  fireEvent.click(screen.getByRole('button', { name: 'Edit selected' }));
  expect(screen.getByTestId('bulk-dialog')).toHaveTextContent('1,3');

  fireEvent.click(screen.getByRole('button', { name: 'Clear selection' }));
  expect(screen.queryByText(/selected$/)).not.toBeInTheDocument();
});

test('the page checkbox selects every contact on the page', () => {
  mockList([contact(1, 'Ann'), contact(2, 'Bob')]);
  renderAt('/contacts');
  tick('Ann');
  fireEvent.click(screen.getByRole('checkbox', { name: 'Select all on this page' }));
  expect(screen.getByText('2 selected')).toBeInTheDocument();
});

test('select all collects every matching contact across pages', async () => {
  mockList([contact(1, 'Ann')], 150);
  const page = (from: number, n: number) => Array.from({ length: n }, (_, i) => contact(from + i, 'X'));
  vi.mocked(getContacts)
    .mockResolvedValueOnce({ contacts: page(1, 100), total: 150, page: 1, limit: 100 } as never)
    .mockResolvedValueOnce({ contacts: page(101, 50), total: 150, page: 2, limit: 100 } as never);
  renderAt('/contacts?search=x');

  tick('Ann');
  fireEvent.click(screen.getByRole('button', { name: 'Select all 150' }));
  await waitFor(() => expect(screen.getByText('150 selected')).toBeInTheDocument());
  expect(vi.mocked(getContacts).mock.calls.map(([p]) => [p.page, p.limit, p.search, p.sort, p.order])).toEqual([
    [1, 100, 'x', 'id', 'desc'],
    [2, 100, 'x', 'id', 'desc'],
  ]);
});

function ShowState() {
  const location = useLocation();
  return <div data-testid="state">{JSON.stringify(location.state)}</div>;
}

test('opening a contact carries its place in the list for previous / next', () => {
  mockList([contact(1, 'Ann'), contact(2, 'Bob')], 30);
  render(
    <DateFormatProvider><SnackbarProvider>
      <MemoryRouter initialEntries={['/contacts?page=2']}>
        <Routes>
          <Route path="/contacts" element={<ContactsPage />} />
          <Route path="/contacts/:id" element={<ShowState />} />
        </Routes>
      </MemoryRouter>
    </SnackbarProvider></DateFormatProvider>,
  );
  fireEvent.click(screen.getByRole('link', { name: /Bob/ }));
  const state = JSON.parse(screen.getByTestId('state').textContent!);
  expect(state.listNav).toMatchObject({ index: 26, total: 30, params: { sort: 'firstname', order: 'asc' } });
  expect(state.listNav.params).not.toHaveProperty('page');
});

test.each(['random-asc', 'updated_at-desc'])('the order %s gives no previous / next', (option) => {
  localStorage.setItem('contacts-sort-option', option);
  mockList([contact(1, 'Ann')]);
  render(
    <DateFormatProvider><SnackbarProvider>
      <MemoryRouter initialEntries={['/contacts']}>
        <Routes>
          <Route path="/contacts" element={<ContactsPage />} />
          <Route path="/contacts/:id" element={<ShowState />} />
        </Routes>
      </MemoryRouter>
    </SnackbarProvider></DateFormatProvider>,
  );
  fireEvent.click(screen.getByRole('link', { name: /Ann/ }));
  expect(JSON.parse(screen.getByTestId('state').textContent!).listNav).toBeUndefined();
});

test('select all keeps nothing when the filters change while it collects', async () => {
  mockList([contact(1, 'Ann')], 5);
  let resolve!: (v: unknown) => void;
  vi.mocked(getContacts).mockReturnValue(new Promise((r) => { resolve = r; }) as never);
  renderAt('/contacts');

  tick('Ann');
  fireEvent.click(screen.getByRole('button', { name: 'Select all 5' }));
  fireEvent.click(screen.getByRole('switch', { name: 'Show archived' }));
  await act(async () => resolve({ contacts: [1, 2, 3, 4, 5].map(id => contact(id, 'X')), total: 5, page: 1, limit: 100 }));
  expect(screen.queryByText(/selected$/)).not.toBeInTheDocument();
});

test('after a bulk edit the message says how many contacts changed, or that none needed to', async () => {
  mockList([contact(1, 'Ann'), contact(2, 'Bob')]);
  renderAt('/contacts');
  tick('Ann');
  fireEvent.click(screen.getByRole('button', { name: 'Edit selected' }));
  fireEvent.click(screen.getByText('finish-2'));
  expect(await screen.findByText('Updated 2 contacts')).toBeInTheDocument();

  tick('Ann');
  fireEvent.click(screen.getByRole('button', { name: 'Edit selected' }));
  fireEvent.click(screen.getByText('finish-0'));
  expect(await screen.findByText(/Nothing was changed/)).toBeInTheDocument();

  tick('Ann');
  fireEvent.click(screen.getByRole('button', { name: 'Edit selected' }));
  fireEvent.click(screen.getByText('finish-1-kept-1'));
  expect(await screen.findByText('Updated 1 contact · 1 kept a value of its own')).toBeInTheDocument();
});

test('select all still applies when the page is turned while it collects', async () => {
  mockList([contact(1, 'Ann')], 30);
  let resolve!: (v: unknown) => void;
  vi.mocked(getContacts).mockReturnValue(new Promise((r) => { resolve = r; }) as never);
  renderAt('/contacts');

  tick('Ann');
  fireEvent.click(screen.getByRole('button', { name: 'Select all 30' }));
  fireEvent.click(screen.getByRole('button', { name: 'Go to page 2' }));
  await act(async () => resolve({ contacts: Array.from({ length: 30 }, (_, i) => contact(i + 1, 'X')), total: 30, page: 1, limit: 100 }));
  expect(screen.getByText('30 selected')).toBeInTheDocument();
});

test('select all applies nothing when the selection is cleared while it collects', async () => {
  mockList([contact(1, 'Ann')], 5);
  let resolve!: (v: unknown) => void;
  vi.mocked(getContacts).mockReturnValue(new Promise((r) => { resolve = r; }) as never);
  renderAt('/contacts');

  tick('Ann');
  fireEvent.click(screen.getByRole('button', { name: 'Select all 5' }));
  fireEvent.click(screen.getByRole('button', { name: 'Clear selection' }));
  await act(async () => resolve({ contacts: [1, 2, 3, 4, 5].map(id => contact(id, 'X')), total: 5, page: 1, limit: 100 }));
  expect(screen.queryByText(/selected$/)).not.toBeInTheDocument();
});

test('a page past the end of a shrunken list moves to the last page there is', async () => {
  mockList([], 30);
  render(
    <DateFormatProvider><SnackbarProvider>
      <MemoryRouter initialEntries={['/contacts?page=3']}>
        <Routes>
          <Route path="/contacts" element={<ContactsPage />} />
        </Routes>
      </MemoryRouter>
    </SnackbarProvider></DateFormatProvider>,
  );
  await waitFor(() => expect(lastParams()).toMatchObject({ page: 2 }));
});

test('a valid page with contacts is left alone', () => {
  mockList([contact(26, 'Kim')], 30);
  renderAt('/contacts?page=2');
  expect(lastParams()).toMatchObject({ page: 2 });
});

function ShowSearch() {
  const navigate = useNavigate();
  return (
    <>
      <div data-testid="url">{useLocation().search}</div>
      <div data-testid="nav-type">{useNavigationType()}</div>
      <button onClick={() => navigate(-1)}>go-back</button>
    </>
  );
}

function renderWithUrl(url: string) {
  render(
    <DateFormatProvider><SnackbarProvider>
      <MemoryRouter initialEntries={[url]}>
        <ContactsPage />
        <ShowSearch />
      </MemoryRouter>
    </SnackbarProvider></DateFormatProvider>,
  );
}

const url = () => new URLSearchParams(screen.getByTestId('url').textContent!);

test('the filters in the URL apply on load, 25 contacts a page', async () => {
  renderWithUrl('/contacts?circle=A&circle=B&match=all&archived=1');
  expect(lastParams()).toMatchObject({
    circles: ['A', 'B'], circleMatch: 'all', includeArchived: true, limit: 25,
  });
  expect(screen.getByRole('switch', { name: 'Show archived' })).toBeChecked();
});

test('an empty circle in the URL is not sent', () => {
  renderAt('/contacts?circle=');
  expect(lastParams()?.circles).toEqual([]);
});

test('changing a filter goes back to page 1 and drops the selection', () => {
  mockList([contact(1, 'Ann')], 60);
  renderWithUrl('/contacts?page=2');
  tick('Ann');
  fireEvent.click(screen.getByRole('switch', { name: 'Show archived' }));
  expect(url().get('archived')).toBe('1');
  expect(url().has('page')).toBe(false);
  expect(screen.queryByText(/selected$/)).not.toBeInTheDocument();
});

test('a circle chip adds its circle to the filter', async () => {
  mockList([{ ...contact(1, 'Ann'), circles: ['Work'] } as never]);
  renderWithUrl('/contacts?circle=A&circle=B');
  fireEvent.click(screen.getByRole('button', { name: 'Work' }));
  expect(url().getAll('circle')).toEqual(['A', 'B', 'Work']);
  expect(lastParams()).toMatchObject({ circles: ['A', 'B', 'Work'] });
});

test('removing the search keeps the other filters', () => {
  mockList([contact(1, 'Ann')]);
  renderWithUrl('/contacts?search=zoe&circle=A&archived=1&page=2');
  fireEvent.click(within(screen.getByRole('button', { name: '"zoe"' })).getByTestId('CancelIcon'));
  expect(url().toString()).toBe('circle=A&archived=1');
});

test.each([
  ['Recently updated', 'updated_at', 'desc'],
  ['Last name A-Z', 'lastname', 'asc'],
  ['Last name Z-A', 'lastname', 'desc'],
])('the list can be sorted: %s', (label, sort, order) => {
  mockList([contact(1, 'Ann')], 60);
  renderWithUrl('/contacts?page=2');
  fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Sort by' }));
  fireEvent.click(within(screen.getByRole('listbox')).getByText(label));
  expect(lastParams()).toMatchObject({ sort, order, page: 1 });
});

test('several circles are picked one after the other, then all of them can be required', async () => {
  vi.mocked(getCircles).mockResolvedValueOnce(['Family', 'Work']);
  mockList([contact(1, 'Ann')], 60);
  renderWithUrl('/contacts?page=2');
  fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Filter by Circle' }));
  fireEvent.click(await screen.findByRole('option', { name: 'Family' }));
  // The list stays open for the next one
  fireEvent.click(screen.getByRole('option', { name: 'Work' }));
  expect(url().getAll('circle')).toEqual(['Family', 'Work']);
  expect(url().has('page')).toBe(false);
  fireEvent.keyDown(screen.getByRole('combobox', { name: 'Filter by Circle' }), { key: 'Escape' });

  fireEvent.click(screen.getByRole('button', { name: 'All' }));
  expect(lastParams()).toMatchObject({ circles: ['Family', 'Work'], circleMatch: 'all' });
  fireEvent.click(screen.getByRole('button', { name: 'Any' }));
  expect(url().has('match')).toBe(false);
});

test('the density is comfortable until compact is chosen, and is remembered', () => {
  renderAt('/contacts');
  expect(screen.getByRole('button', { name: 'Comfortable' })).toHaveAttribute('aria-pressed', 'true');
  fireEvent.click(screen.getByRole('button', { name: 'Compact' }));
  expect(localStorage.getItem('contacts-density')).toBe('compact');
  cleanup();
  renderAt('/contacts');
  expect(screen.getByRole('button', { name: 'Compact' })).toHaveAttribute('aria-pressed', 'true');
});

test('going back after an empty result keeps the page it returns to', async () => {
  const actual = await vi.importActual<typeof import('./hooks/useContacts')>('./hooks/useContacts');
  vi.mocked(useContacts).mockImplementation(actual.useContacts);
  localStorage.setItem('user_info', JSON.stringify({ user_id: 1, username: 'anna', is_admin: false }));
  vi.mocked(getContacts).mockImplementation(async (p = {}) => (p.includeArchived
    ? { contacts: [], total: 0, page: 1, limit: 25 }
    : { contacts: [contact(1, 'Ann')], total: 60, page: p.page ?? 1, limit: 25 }) as never);
  renderWithUrl('/contacts?page=3');
  await screen.findByRole('link', { name: /Ann/ });

  fireEvent.click(screen.getByRole('switch', { name: 'Show archived' }));
  await waitFor(() => expect(screen.queryByRole('link', { name: /Ann/ })).not.toBeInTheDocument());
  fireEvent.click(screen.getByText('go-back'));

  await screen.findByRole('link', { name: /Ann/ });
  expect(url().toString()).toBe('page=3');
});

test('moving a page past the end back does not add a history entry', async () => {
  mockList([], 30);
  renderWithUrl('/contacts?page=3');
  await waitFor(() => expect(url().get('page')).toBe('2'));
  expect(screen.getByTestId('nav-type')).toHaveTextContent('REPLACE');
});

test('a new sort goes to page 1 without adding a history entry', () => {
  mockList([contact(1, 'Ann')], 60);
  renderWithUrl('/contacts?page=2');
  fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Sort by' }));
  fireEvent.click(within(screen.getByRole('listbox')).getByText('Recently updated'));
  expect(url().has('page')).toBe(false);
  expect(screen.getByTestId('nav-type')).toHaveTextContent('REPLACE');
});

test('requiring all circles is dropped with fewer than two', () => {
  mockList([contact(1, 'Ann')]);
  renderWithUrl('/contacts?circle=A&circle=B&match=all');
  fireEvent.click(within(screen.getAllByRole('button', { name: 'B' }).at(-1)!).getByTestId('CancelIcon'));
  expect(url().getAll('circle')).toEqual(['A']);
  expect(url().has('match')).toBe(false);
});

// One act() around both clicks: nothing is rendered between the two changes
test('two circles picked before the first has rendered are both kept', async () => {
  vi.mocked(getCircles).mockResolvedValueOnce(['Family', 'Work']);
  mockList([contact(1, 'Ann')]);
  renderWithUrl('/contacts');
  fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Filter by Circle' }));
  const family = await screen.findByRole('option', { name: 'Family' });
  act(() => {
    fireEvent.click(family);
    fireEvent.click(screen.getByRole('option', { name: 'Work' }));
  });
  expect(url().getAll('circle')).toEqual(['Family', 'Work']);
});

test('quick changes of different filters keep each other, also after going back', async () => {
  vi.mocked(getCircles).mockResolvedValueOnce(['Family']);
  mockList([contact(1, 'Ann')]);
  renderWithUrl('/contacts?circle=A');
  fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Filter by Circle' }));
  const family = await screen.findByRole('option', { name: 'Family' });
  const archived = screen.getByRole('switch', { name: 'Show archived', hidden: true });
  act(() => {
    fireEvent.click(family);
    fireEvent.click(archived);
  });
  expect(url().getAll('circle')).toEqual(['A', 'Family']);
  expect(url().get('archived')).toBe('1');

  fireEvent.keyDown(screen.getByRole('combobox', { name: 'Filter by Circle' }), { key: 'Escape' });
  // Two changes, two steps back: the next change starts from where Back landed
  fireEvent.click(screen.getByText('go-back'));
  fireEvent.click(screen.getByText('go-back'));
  fireEvent.click(screen.getByRole('switch', { name: 'Show archived' }));
  expect(url().toString()).toBe('circle=A&archived=1');
});

test('a circle chip already in the filter does nothing', () => {
  mockList([{ ...contact(1, 'Ann'), circles: ['Work'] } as never], 60);
  renderWithUrl('/contacts?circle=Work&page=2');
  fireEvent.click(within(screen.getByRole('link', { name: 'Ann' }).closest('.MuiCard-root') as HTMLElement)
    .getByRole('button', { name: 'Work' }));
  expect(url().toString()).toBe('circle=Work&page=2');
  expect(screen.getByTestId('nav-type')).toHaveTextContent('POP');
});

test.each([
  ['a contact is unticked', () => tick('Ann')],
  ['the page is ticked', () => fireEvent.click(screen.getByRole('checkbox', { name: 'Select all on this page' }))],
  ['a bulk edit completes', () => fireEvent.click(screen.getByText('finish-2'))],
])('a pending select all is dropped when %s', async (_, change) => {
  mockList([contact(1, 'Ann'), contact(2, 'Bob')], 5);
  let resolve!: (v: unknown) => void;
  vi.mocked(getContacts).mockReturnValue(new Promise((r) => { resolve = r; }) as never);
  renderAt('/contacts');

  tick('Ann');
  fireEvent.click(screen.getByRole('button', { name: 'Select all 5' }));
  fireEvent.click(screen.getByRole('button', { name: 'Edit selected' }));
  await act(async () => change());
  await act(async () => resolve({ contacts: [1, 2, 3, 4, 5].map(id => contact(id, 'X')), total: 5, page: 1, limit: 100 }));
  expect(screen.queryByText('5 selected')).not.toBeInTheDocument();
});

test('a circle filter counts every match, not only the page shown', () => {
  vi.mocked(useContacts).mockReturnValue({ contacts: [{ ID: 1, firstname: 'Ann', lastname: '' }] as never, total: 40, page: 1, settled: true, loading: false, error: null, refetch: vi.fn() });
  renderAt('/contacts?circle=Work');
  expect(screen.getByText("40 contacts in 'Work'")).toBeInTheDocument();
});
