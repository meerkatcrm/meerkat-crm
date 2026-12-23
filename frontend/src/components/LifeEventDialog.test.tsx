import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import LifeEventDialog from './LifeEventDialog';
import ContactTimeline, { sortTimeline, TimelineEntry } from './ContactTimeline';
import * as api from '../api/lifeEvents';
import type { LifeEvent } from '../api/lifeEvents';

vi.mock('../api/lifeEvents', async (importOriginal) => ({
  ...(await importOriginal<typeof api>()),
  createLifeEvent: vi.fn().mockResolvedValue(undefined),
  updateLifeEvent: vi.fn().mockResolvedValue(undefined),
  deleteLifeEvent: vi.fn().mockResolvedValue(undefined),
}));

beforeEach(() => {
  localStorage.setItem('dateFormat', 'eu');
  vi.clearAllMocks();
});
afterEach(cleanup);

function renderDialog(event?: LifeEvent) {
  const p = { onClose: vi.fn(), onSaved: vi.fn().mockResolvedValue(undefined) };
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <LifeEventDialog contactId={7} event={event} {...p} />
      </DateFormatProvider>
    </I18nextProvider>
  );
  return p;
}

const pick = (option: string) => {
  fireEvent.mouseDown(screen.getByRole('combobox'));
  fireEvent.click(within(screen.getByRole('listbox')).getByText(option));
};
const type = (label: RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const save = () => fireEvent.click(screen.getByRole('button', { name: 'Save' }));

test('a listed event is saved under its name, with the date in the stored format', async () => {
  const p = renderDialog();
  pick('Wedding');
  type(/^Date/, '01.06.2015');
  type(/^Note/, ' By the lake ');
  save();
  await waitFor(() => expect(p.onClose).toHaveBeenCalled());
  expect(api.createLifeEvent).toHaveBeenCalledWith(7, { type: 'Wedding', date: '2015-06-01', note: 'By the lake' });
  expect(p.onSaved).toHaveBeenCalled();
});

test('an event of the user\'s own is free text, and its year is optional', async () => {
  const p = renderDialog();
  pick('Custom event...');
  type(/^Enter custom event/, 'Moved to Berlin');
  type(/^Date/, '15.01.');
  save();
  await waitFor(() => expect(p.onClose).toHaveBeenCalled());
  expect(api.createLifeEvent).toHaveBeenCalledWith(7, { type: 'Moved to Berlin', date: '--01-15', note: '' });
});

test('an event needs a type and a date that exists', () => {
  renderDialog();
  type(/^Date/, '31.02.2015');
  save();
  expect(screen.getByRole('dialog')).toHaveTextContent('Invalid date. Check the date');
  expect(screen.getByRole('dialog')).toHaveTextContent('Event is required');
  expect(api.createLifeEvent).not.toHaveBeenCalled();
});

test('editing starts from the event, a type that is not listed as custom, and can delete it', async () => {
  const p = renderDialog({ ID: 3, contact_id: 7, type: 'Moved to Berlin', date: '2020-01-15', note: 'Kreuzberg' });
  expect(screen.getByLabelText(/^Enter custom event/)).toHaveValue('Moved to Berlin');
  expect(screen.getByLabelText(/^Date/)).toHaveValue('15.01.2020');
  type(/^Note/, '');
  save();
  await waitFor(() => expect(p.onClose).toHaveBeenCalled());
  expect(api.updateLifeEvent).toHaveBeenCalledWith(7, 3, { type: 'Moved to Berlin', date: '2020-01-15', note: '' });

  cleanup();
  const again = renderDialog({ ID: 3, contact_id: 7, type: 'Wedding', date: '--06-01', note: '' });
  fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
  expect(await screen.findByText('Delete this life event?')).toBeInTheDocument();
  fireEvent.click(await screen.findByRole('button', { name: 'Delete', hidden: false }));
  await waitFor(() => expect(again.onClose).toHaveBeenCalled());
  expect(api.deleteLifeEvent).toHaveBeenCalledWith(7, 3);
});

test('the timeline shows life events by date, those without a year last, and opens them for editing', () => {
  const event = (ID: number, type: string, date: string, note = ''): TimelineEntry =>
    ({ type: 'life_event', data: { ID, contact_id: 7, type, date, note }, date });
  const items = sortTimeline([
    event(1, 'Anniversary', '--06-01'),
    event(2, 'Wedding', '2015-06-01', 'By the lake'),
    event(3, 'Moved to Berlin', '2020-01-15'),
  ]);
  expect(items.map((item) => item.data.ID)).toEqual([3, 2, 1]);

  const onEditLifeEvent = vi.fn();
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <MemoryRouter>
          <ContactTimeline timelineItems={items} onEditItem={vi.fn()} onEditLifeEvent={onEditLifeEvent} />
        </MemoryRouter>
      </DateFormatProvider>
    </I18nextProvider>
  );
  expect(screen.getByText('Moved to Berlin')).toBeInTheDocument();
  expect(screen.getByText('15.01.2020')).toBeInTheDocument();
  expect(screen.getByText('By the lake')).toBeInTheDocument();
  expect(screen.getByText('01.06.')).toBeInTheDocument(); // no year
  fireEvent.click(screen.getAllByRole('button', { name: 'Edit' })[1]);
  expect(onEditLifeEvent).toHaveBeenCalledWith(items[1].data);
});

test('what the server refuses is said in the dialog, not on a field', async () => {
  vi.mocked(api.createLifeEvent).mockRejectedValueOnce(new Error('boom'));
  const p = renderDialog();
  pick('Wedding');
  type(/^Date/, '01.06.2015');
  save();
  expect(await screen.findByRole('alert')).toHaveTextContent('Could not save the life event.');
  expect(screen.getByLabelText(/^Note/)).not.toBeInvalid();
  expect(p.onClose).not.toHaveBeenCalled();
});
