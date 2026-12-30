import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { I18nextProvider } from 'react-i18next';
import i18n from './i18n/config';
import { SnackbarProvider } from './context/SnackbarContext';
import CirclesPage from './CirclesPage';
import type { Circle } from './api/circles';

const circlesApi = vi.hoisted(() => ({
  getCircleDetails: vi.fn(),
  createCircle: vi.fn(),
  updateCircle: vi.fn(),
  deleteCircle: vi.fn(),
}));
vi.mock('./api/circles', () => circlesApi);

const contactsApi = vi.hoisted(() => ({
  getCircleContacts: vi.fn(),
  getContacts: vi.fn(),
  bulkUpdateContacts: vi.fn(),
}));
vi.mock('./api/contacts', () => contactsApi);

const circles: Circle[] = [
  { name: 'Book club', color: '#1976d2', description: 'Monthly, at the library', contact_count: 0 },
  { name: 'Family', color: '', description: '', contact_count: 2 },
];
const family = [
  { ID: 1, firstname: 'Ada', lastname: 'Lovelace' },
  { ID: 2, firstname: 'Bob', lastname: '' },
];

beforeEach(() => {
  i18n.changeLanguage('en');
  circlesApi.getCircleDetails.mockResolvedValue(circles);
  circlesApi.createCircle.mockResolvedValue(undefined);
  circlesApi.updateCircle.mockResolvedValue(undefined);
  circlesApi.deleteCircle.mockResolvedValue(undefined);
  contactsApi.getCircleContacts.mockImplementation(async (name: string) => (name === 'Family' ? family : []));
  contactsApi.getContacts.mockResolvedValue({ contacts: [], total: 0 });
  contactsApi.bulkUpdateContacts.mockResolvedValue({});
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function renderPage(path = '/circles') {
  render(
    <I18nextProvider i18n={i18n}>
      <SnackbarProvider>
        <MemoryRouter initialEntries={[path]}>
          <CirclesPage />
        </MemoryRouter>
      </SnackbarProvider>
    </I18nextProvider>
  );
}

test('lists the circles and shows the first one, empty or not', async () => {
  renderPage();

  const list = await screen.findByRole('list', { name: 'Circles' });
  expect(within(list).getByText('Book club')).toBeInTheDocument();
  expect(within(list).getByText('Family')).toBeInTheDocument();
  expect(screen.getByRole('heading', { name: 'Book club' })).toBeInTheDocument();
  expect(screen.getByText('Monthly, at the library')).toBeInTheDocument();
  expect(await screen.findByText('No contacts in this circle yet.')).toBeInTheDocument();
});

test('shows the contacts of the circle in the address and takes one out', async () => {
  renderPage('/circles?circle=Family');

  expect(await screen.findByRole('link', { name: 'Ada Lovelace' })).toHaveAttribute('href', '/contacts/1');
  fireEvent.click(screen.getByRole('button', { name: 'Remove Bob from the circle' }));

  await waitFor(() =>
    expect(contactsApi.bulkUpdateContacts).toHaveBeenCalledWith({ contact_ids: [2], remove_circles: ['Family'] })
  );
  expect(await screen.findByText('Bob removed from "Family"')).toBeInTheDocument();
});

test('creates a circle with a colour and a description', async () => {
  renderPage();
  await screen.findByRole('heading', { name: 'Book club' });

  fireEvent.click(screen.getByRole('button', { name: 'New circle' }));
  const dialog = await screen.findByRole('dialog');
  // Without a name nothing is sent.
  fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('Enter a name for the circle.');

  fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: ' Neighbours ' } });
  fireEvent.click(within(dialog).getByRole('radio', { name: '#2e7d32' }));
  fireEvent.change(within(dialog).getByLabelText('Description'), { target: { value: 'Our street' } });
  fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));

  await waitFor(() =>
    expect(circlesApi.createCircle).toHaveBeenCalledWith({ name: 'Neighbours', color: '#2e7d32', description: 'Our street' })
  );
});

test('renames a circle only when its name changed', async () => {
  renderPage('/circles?circle=Family');
  await screen.findByRole('heading', { name: 'Family' });

  fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
  let dialog = await screen.findByRole('dialog');
  fireEvent.click(within(dialog).getByRole('radio', { name: '#d32f2f' }));
  fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
  await waitFor(() =>
    expect(circlesApi.updateCircle).toHaveBeenCalledWith({ name: 'Family', new_name: undefined, color: '#d32f2f', description: '' })
  );
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

  fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
  dialog = await screen.findByRole('dialog');
  fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Relatives' } });
  expect(within(dialog).getByText('The circle is renamed on its 2 contacts too.')).toBeInTheDocument();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
  await waitFor(() =>
    expect(circlesApi.updateCircle).toHaveBeenLastCalledWith({ name: 'Family', new_name: 'Relatives', color: '', description: '' })
  );
});

test('deletes a circle after asking, and says the contacts are kept', async () => {
  renderPage('/circles?circle=Family');
  await screen.findByRole('heading', { name: 'Family' });

  fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
  const dialog = await screen.findByRole('dialog');
  expect(within(dialog).getByText(/Its 2 contacts are kept/)).toBeInTheDocument();
  expect(circlesApi.deleteCircle).not.toHaveBeenCalled();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));

  await waitFor(() => expect(circlesApi.deleteCircle).toHaveBeenCalledWith('Family'));
});

test('stays on the circle when deleting it fails', async () => {
  circlesApi.deleteCircle.mockRejectedValue(new Error('gone wrong'));
  renderPage('/circles?circle=Family');
  await screen.findByRole('heading', { name: 'Family' });

  fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
  fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Delete' }));

  await waitFor(() => expect(circlesApi.deleteCircle).toHaveBeenCalled());
  expect(await screen.findByText('gone wrong')).toBeInTheDocument();
  // Found once the confirmation has closed and no longer hides the page.
  expect(await screen.findByRole('heading', { name: 'Family' })).toBeInTheDocument();
});

test('moves the colour choice with the arrow keys', async () => {
  renderPage();
  await screen.findByRole('heading', { name: 'Book club' });
  fireEvent.click(screen.getByRole('button', { name: 'New circle' }));
  const dialog = await screen.findByRole('dialog');

  const none = within(dialog).getByRole('radio', { name: 'No color' });
  expect(none).toHaveAttribute('tabindex', '0');
  fireEvent.keyDown(none, { key: 'ArrowRight' });

  const first = within(dialog).getByRole('radio', { name: '#d32f2f' });
  expect(first).toBeChecked();
  expect(first).toHaveFocus();
  expect(none).toHaveAttribute('tabindex', '-1');
  fireEvent.keyDown(first, { key: 'ArrowLeft' });
  fireEvent.keyDown(none, { key: 'ArrowLeft' });
  expect(within(dialog).getByRole('radio', { name: '#546e7a' })).toBeChecked();
});
