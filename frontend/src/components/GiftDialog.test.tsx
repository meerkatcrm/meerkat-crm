import { test, expect, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor, cleanup } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import GiftDialog from './GiftDialog';
import type { Gift } from '../api/gifts';

vi.mock('../hooks/useContactSearch', () => ({
  useContactSearch: () => ({ options: [], loading: false, search: '', setSearch: vi.fn() }),
}));

afterEach(() => {
  cleanup();
  window.localStorage.removeItem('dateFormat');
});

const anna = { ID: 7, firstname: 'Anna', lastname: 'Schmidt', nickname: '' };
const ben = { ID: 8, firstname: 'Ben', lastname: '', nickname: '', circles: [] };

function renderDialog(props: Partial<React.ComponentProps<typeof GiftDialog>> = {}) {
  const p = { open: true, onClose: vi.fn(), onSave: vi.fn().mockResolvedValue(undefined), contact: anna, ...props };
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <GiftDialog {...p} />
      </DateFormatProvider>
    </I18nextProvider>
  );
  return p;
}

const type = (label: RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });

test('a new gift is an idea for the contact whose page it is added on', async () => {
  const p = renderDialog();
  expect(screen.getByText('Anna Schmidt')).toBeInTheDocument();
  type(/^Gift/, '  Climbing shoes ');
  type(/^Link/, 'https://example.com/shoes');
  fireEvent.click(screen.getByText('Save'));
  await waitFor(() =>
    expect(p.onSave).toHaveBeenCalledWith({
      title: 'Climbing shoes', description: '', url: 'https://example.com/shoes', status: 'idea', date: '', contact_ids: [7],
    })
  );
});

test('a gift needs a title, and a date the user can read back', () => {
  const p = renderDialog();
  fireEvent.click(screen.getByText('Save'));
  expect(screen.getByRole('alert')).toHaveTextContent('Enter what the gift is');

  type(/^Gift/, 'Book');
  type(/^Planned for/, 'at Christmas');
  fireEvent.click(screen.getByText('Save'));
  expect(screen.getByRole('alert')).toHaveTextContent('Dates must be YYYY, MM.YYYY, or DD.MM.YYYY');
  expect(p.onSave).not.toHaveBeenCalled();
});

test('editing keeps every contact of the gift and saves the new status and date', async () => {
  const gift: Gift = {
    ID: 3, CreatedAt: '', UpdatedAt: '', title: 'Board game', description: 'The co-op one', url: '',
    status: 'idea', date: '', contacts: [{ ...anna, circles: [] }, ben],
  };
  const p = renderDialog({ gift });
  expect(screen.getByText('Ben')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Given' }));
  type(/^Date/, '24.12.2026');
  fireEvent.click(screen.getByText('Save'));
  await waitFor(() =>
    expect(p.onSave).toHaveBeenCalledWith({
      title: 'Board game', description: 'The co-op one', url: '', status: 'given', date: '2026-12-24', contact_ids: [7, 8],
    })
  );
});

test('what the server refuses is shown and the dialog stays open', async () => {
  const p = renderDialog({ onSave: vi.fn().mockRejectedValue(new Error('url is invalid')) });
  type(/^Gift/, 'Book');
  fireEvent.click(screen.getByText('Save'));
  expect(await screen.findByRole('alert')).toHaveTextContent('url is invalid');
  expect(p.onClose).not.toHaveBeenCalled();
});
