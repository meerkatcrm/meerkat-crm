import { test, expect, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, within, cleanup } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import GiftList from './GiftList';
import type { Gift } from '../api/gifts';

afterEach(cleanup);

const contact = (ID: number, firstname: string) => ({ ID, firstname, lastname: '', nickname: '', circles: [] });
const gift = (over: Partial<Gift>): Gift => ({
  ID: 1, CreatedAt: '', UpdatedAt: '', title: 'Gift', description: '', url: '', status: 'idea', date: '',
  contacts: [contact(7, 'Anna')], ...over,
});

function renderList(gifts: Gift[]) {
  const p = { gifts, contactId: 7, onEdit: vi.fn(), onDelete: vi.fn(), onMarkGiven: vi.fn() };
  render(
    <MemoryRouter>
      <I18nextProvider i18n={i18n}>
        <DateFormatProvider>
          <GiftList {...p} />
        </DateFormatProvider>
      </I18nextProvider>
    </MemoryRouter>
  );
  return p;
}

test('gifts are grouped by what they are, and name the other contacts they are for', () => {
  renderList([
    gift({ ID: 1, title: 'Board game', contacts: [contact(7, 'Anna'), contact(8, 'Ben')] }),
    gift({ ID: 2, title: 'Cookbook', status: 'given', date: '2025-12-24' }),
    gift({ ID: 3, title: 'Scarf', status: 'received', date: '2024', url: 'example.com/scarf' }),
  ]);
  const ideas = within(screen.getByRole('region', { name: 'Ideas' }));
  expect(ideas.getByText('Board game')).toBeInTheDocument();
  expect(ideas.getByRole('link', { name: 'Ben' })).toHaveAttribute('href', '/contacts/8');
  expect(ideas.queryByRole('link', { name: 'Anna' })).not.toBeInTheDocument();

  expect(within(screen.getByRole('region', { name: 'Given' })).getByText('24.12.2025')).toBeInTheDocument();
  const received = within(screen.getByRole('region', { name: 'Received' }));
  expect(received.getByText('2024')).toBeInTheDocument();
  expect(received.getByRole('link', { name: /Open link/ })).toHaveAttribute('href', 'https://example.com/scarf');
});

test('only an idea can be marked as given', () => {
  const idea = gift({ ID: 1, title: 'Board game' });
  const p = renderList([idea, gift({ ID: 2, title: 'Cookbook', status: 'given' })]);
  const buttons = screen.getAllByRole('button', { name: 'Mark as given' });
  expect(buttons).toHaveLength(1);
  fireEvent.click(buttons[0]);
  expect(p.onMarkGiven).toHaveBeenCalledWith(idea);
});

test('deleting asks first, by the name of the gift', async () => {
  const p = renderList([gift({ ID: 5, title: 'Board game' })]);
  fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
  expect(await screen.findByText('Delete the gift "Board game"?')).toBeInTheDocument();
  expect(p.onDelete).not.toHaveBeenCalled();
});

test('says so when there is nothing yet', () => {
  renderList([]);
  expect(screen.getByText('No gifts or gift ideas yet')).toBeInTheDocument();
});
