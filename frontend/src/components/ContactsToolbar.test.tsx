import { test, expect, vi, afterEach } from 'vitest';
import { render, screen, cleanup, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import '../i18n/config';
import ContactsToolbar from './ContactsToolbar';

afterEach(cleanup);

function renderToolbar(props: Partial<React.ComponentProps<typeof ContactsToolbar>> = {}) {
  const handlers = { onFilter: vi.fn(), onDensityChange: vi.fn() };
  render(
    <MemoryRouter><ContactsToolbar
      circles={['A', 'B']}
      selectedCircles={[]}
      circleMatch="any"
      sort="id-desc"
      searching={false}
      showArchived={false}
      density="comfortable"
      onSortChange={vi.fn()}
      onImport={vi.fn()}
      onAdd={vi.fn()}
      {...handlers}
      {...props}
    /></MemoryRouter>,
  );
  return handlers;
}

const matchGroup = () => screen.queryByRole('group', { name: 'Circle match' });

test.each([[[]], [['A']]])('Any/All is hidden with circles %j', (selected) => {
  renderToolbar({ selectedCircles: selected });
  expect(matchGroup()).not.toBeInTheDocument();
});

test('with two circles Any/All shows and writes the match filter', () => {
  const { onFilter } = renderToolbar({ selectedCircles: ['A', 'B'] });
  expect(matchGroup()).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Any' })).toHaveAttribute('aria-pressed', 'true');
  fireEvent.click(screen.getByRole('button', { name: 'All' }));
  expect(onFilter).toHaveBeenCalledWith('match', 'all');
});

test('a density is picked, and picking it again changes nothing', () => {
  const { onDensityChange } = renderToolbar();
  fireEvent.click(screen.getByRole('button', { name: 'Comfortable' }));
  expect(onDensityChange).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Compact' }));
  expect(onDensityChange).toHaveBeenCalledWith('compact');
});
