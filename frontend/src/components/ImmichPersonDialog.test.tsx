import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import ImmichPersonDialog from './ImmichPersonDialog';

const api = vi.hoisted(() => ({
  getImmichPeople: vi.fn(),
  linkImmichPerson: vi.fn(),
  unlinkImmichPerson: vi.fn(),
  immichThumbnailUrl: (id: string) => `/thumb/${id}`,
}));
vi.mock('../api/immich', () => api);

const people = [
  { id: 'ada', name: 'Ada Lovelace', birth_date: '', contact_id: 0 },
  { id: 'bob', name: 'Bob Builder', birth_date: '', contact_id: 9 },
];
const onChanged = vi.fn();
const onClose = vi.fn();

beforeEach(() => {
  i18n.changeLanguage('en');
  api.getImmichPeople.mockResolvedValue(people);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function renderDialog(personId: string) {
  render(
    <I18nextProvider i18n={i18n}>
      <ImmichPersonDialog
        open
        onClose={onClose}
        contactId={7}
        personId={personId}
        webUrl="https://photos.example.com"
        onChanged={onChanged}
      />
    </I18nextProvider>
  );
}

test('an unlinked contact picks a person; one linked elsewhere cannot be picked', async () => {
  const updated = { immich_person_id: 'ada' };
  api.linkImmichPerson.mockResolvedValue(updated);
  renderDialog('');

  expect(await screen.findByRole('button', { name: /Bob Builder.*Linked to another contact/ })).toHaveAttribute('aria-disabled', 'true');
  fireEvent.change(screen.getByLabelText('Search people'), { target: { value: 'lov' } });
  expect(screen.queryByText('Bob Builder')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Ada Lovelace' }));

  await waitFor(() => expect(onChanged).toHaveBeenCalledWith(updated));
  expect(api.linkImmichPerson).toHaveBeenCalledWith(7, 'ada');
  expect(onClose).toHaveBeenCalled();
});

test('a linked contact opens the person in Immich, takes the photo or removes the link', async () => {
  api.linkImmichPerson.mockResolvedValue({ immich_person_id: 'ada' });
  api.unlinkImmichPerson.mockResolvedValue({ immich_person_id: '' });
  renderDialog('ada');

  expect(await screen.findByText('Ada Lovelace')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Open in Immich' })).toHaveAttribute('href', 'https://photos.example.com/people/ada');

  fireEvent.click(screen.getByRole('button', { name: 'Use the Immich photo' }));
  await waitFor(() => expect(api.linkImmichPerson).toHaveBeenCalledWith(7, 'ada', true));

  fireEvent.click(screen.getByRole('button', { name: 'Remove link' }));
  await waitFor(() => expect(onChanged).toHaveBeenLastCalledWith({ immich_person_id: '' }));
});

test('a failure stays in the dialog', async () => {
  api.getImmichPeople.mockRejectedValue(new Error('the server could not be reached'));
  renderDialog('');

  expect(await screen.findByText('the server could not be reached')).toBeInTheDocument();
  expect(onClose).not.toHaveBeenCalled();
});

test('a link can be removed while Immich cannot be reached', async () => {
  api.getImmichPeople.mockRejectedValue(new Error('the server could not be reached'));
  api.unlinkImmichPerson.mockResolvedValue({ immich_person_id: '' });
  renderDialog('ada');

  expect(await screen.findByRole('button', { name: 'Use the Immich photo' })).toBeDisabled();
  fireEvent.click(screen.getByRole('button', { name: 'Remove link' }));
  await waitFor(() => expect(onChanged).toHaveBeenCalledWith({ immich_person_id: '' }));
});
