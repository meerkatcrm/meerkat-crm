import { test, expect, vi, beforeEach, afterEach } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import AddActivityDialog from './AddActivityDialog';
import * as contactsApi from '../api/contacts';

vi.mock('../api/contacts');
const mocked = vi.mocked(contactsApi);
const anna = { ID: 7, firstname: 'Anna', lastname: 'Schmidt' } as contactsApi.Contact;

beforeEach(() => {
  vi.resetAllMocks();
  mocked.getCircles.mockResolvedValue([]);
});
afterEach(cleanup);

test('saving waits for the preselected contact, so the activity is not stored without it', async () => {
  let resolve!: (r: contactsApi.Contact) => void;
  // The preselected contact is fetched by id, so it is found however many contacts exist;
  // the picker's own list (which does not contain it here) is a separate request.
  mocked.getContact.mockImplementationOnce(() => new Promise((r) => { resolve = r; }));
  mocked.getContacts.mockResolvedValue({ contacts: [], total: 0, page: 1, limit: 100 });
  const onSave = vi.fn().mockResolvedValue(undefined);
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <AddActivityDialog open onClose={vi.fn()} onSave={onSave} preselectedContactId={7} />
      </DateFormatProvider>
    </I18nextProvider>
  );
  fireEvent.change(screen.getByRole('textbox', { name: /^Title/ }), { target: { value: 'Coffee' } });
  const save = await screen.findByRole('button', { name: 'Save' });
  await waitFor(() => expect(save).toBeDisabled());

  expect(mocked.getContact).toHaveBeenCalledWith(7, expect.any(Array));
  await act(async () => resolve(anna));
  await waitFor(() => expect(save).toBeEnabled());
  fireEvent.click(save);

  await waitFor(() => expect(onSave).toHaveBeenCalled());
  expect(onSave.mock.calls[0][0].contact_ids).toEqual([7]);
});

test('adding a circle adds its contacts without duplicating one already selected', async () => {
  const ben = { ID: 8, firstname: 'Ben', lastname: 'Braun' } as contactsApi.Contact;
  mocked.getContact.mockResolvedValue(anna);
  mocked.getContacts.mockResolvedValue({ contacts: [], total: 0, page: 1, limit: 100 });
  mocked.getCircles.mockResolvedValue(['Friends']);
  mocked.getCircleContacts.mockResolvedValue([anna, ben]);
  const onSave = vi.fn().mockResolvedValue(undefined);
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <AddActivityDialog open onClose={vi.fn()} onSave={onSave} preselectedContactId={7} />
      </DateFormatProvider>
    </I18nextProvider>
  );
  fireEvent.change(screen.getByRole('textbox', { name: /^Title/ }), { target: { value: 'Dinner' } });
  await screen.findByText('Anna Schmidt');

  fireEvent.click(await screen.findByRole('button', { name: 'Add circle' }));
  fireEvent.click(screen.getByRole('menuitem', { name: 'Friends' }));
  await screen.findByText('Ben Braun');
  expect(mocked.getCircleContacts).toHaveBeenCalledWith('Friends');

  // Save is held until the circle has finished loading, a moment after the chip shows.
  await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled());
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(onSave).toHaveBeenCalled());
  expect(onSave.mock.calls[0][0].contact_ids).toEqual([7, 8]);
});

test('an end date after the date is saved with the activity; one before it is refused', async () => {
  mocked.getContacts.mockResolvedValue({ contacts: [], total: 0, page: 1, limit: 100 });
  const onSave = vi.fn().mockResolvedValue(undefined);
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <AddActivityDialog open onClose={vi.fn()} onSave={onSave} />
      </DateFormatProvider>
    </I18nextProvider>
  );
  fireEvent.change(screen.getByRole('textbox', { name: /^Title/ }), { target: { value: 'Trip' } });
  fireEvent.change(screen.getByRole('textbox', { name: /^Date/ }), { target: { value: '10.07.2026' } });
  const endDate = screen.getByRole('textbox', { name: /^End date/ });

  fireEvent.change(endDate, { target: { value: '09.07.2026' } });
  expect(screen.getByText('The end date must be a valid date on or after the date')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(onSave).not.toHaveBeenCalled();

  fireEvent.change(endDate, { target: { value: '14.07.2026' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(onSave).toHaveBeenCalled());
  expect(onSave.mock.calls[0][0]).toMatchObject({ date: '2026-07-10', end_date: '2026-07-14T00:00:00.000Z' });
});

test('the end date is not judged while either date is still being typed', () => {
  mocked.getContacts.mockResolvedValue({ contacts: [], total: 0, page: 1, limit: 100 });
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <AddActivityDialog open onClose={vi.fn()} onSave={vi.fn()} />
      </DateFormatProvider>
    </I18nextProvider>
  );
  const endDateError = 'The end date must be a valid date on or after the date';
  const endDate = screen.getByRole('textbox', { name: /^End date/ });
  fireEvent.change(endDate, { target: { value: '05.0' } });
  expect(screen.queryByText(endDateError)).not.toBeInTheDocument();
  fireEvent.blur(endDate);
  expect(screen.getByText(endDateError)).toBeInTheDocument();
  fireEvent.change(endDate, { target: { value: '05.01.2020' } });
  expect(screen.getByText(endDateError)).toBeInTheDocument();

  fireEvent.change(screen.getByRole('textbox', { name: /^Date/ }), { target: { value: '01.0' } });
  expect(screen.queryByText(endDateError)).not.toBeInTheDocument();

  fireEvent.change(screen.getByRole('textbox', { name: /^Date/ }), { target: { value: '01.01.2020' } });
  expect(screen.queryByText(endDateError)).not.toBeInTheDocument();
});
