import { test, expect, vi, afterEach } from 'vitest';
import { render, screen, cleanup, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import ContactRow from './ContactRow';

afterEach(cleanup);

const value = (v: string) => ({ value: v, type: 'home' });
const ann = {
  ID: 1, firstname: 'Ann', lastname: 'Lee', UpdatedAt: '2026-03-04T12:00:00Z',
  phones: [value('+49 30 123456'), value('+33612345678')],
  emails: [value('ann@home.org'), value('ann@work.org'), value('ann@old.org')],
  circles: ['Family', 'Work', 'Golf', 'Work'],
};

function renderRow(props: Partial<React.ComponentProps<typeof ContactRow>> = {}) {
  const handlers = { onToggle: vi.fn(), onCircleClick: vi.fn() };
  const view = render(
    <DateFormatProvider>
      <MemoryRouter>
        <ContactRow contact={ann as never} compact={false} selected={false} isSelf={false} searchTerm="" {...handlers} {...props} />
      </MemoryRouter>
    </DateFormatProvider>,
  );
  return { ...handlers, ...view };
}

test('a row shows the first phone and e-mail, two circles, what is left over, and the update date', () => {
  renderRow();
  expect(screen.getByRole('link', { name: '+49 30 123456' })).toHaveAttribute('href', 'tel:+4930123456');
  expect(screen.getByRole('link', { name: 'ann@home.org' })).toHaveAttribute('href', 'mailto:ann@home.org');
  expect(screen.getByText('+1', { selector: '[data-more="phones"]' })).toBeInTheDocument();
  expect(screen.getByText('+2', { selector: '[data-more="emails"]' })).toBeInTheDocument();
  expect(screen.getByText('+1', { selector: '[data-more="circles"]' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Golf' })).not.toBeInTheDocument();
  expect(screen.getByText('Updated 04.03.2026')).toBeInTheDocument();
});

test('while searching a row shows the value that matches', () => {
  renderRow({ searchTerm: '06 12 34' });
  expect(screen.getByRole('link', { name: '+33612345678' })).toBeInTheDocument();
  cleanup();
  renderRow({ searchTerm: 'work' });
  expect(screen.getByRole('link', { name: 'ann@work.org' })).toBeInTheDocument();
});

test('the avatar selects, the name opens, and no control is inside another', () => {
  const { onToggle, onCircleClick, container } = renderRow({ isSelf: true });
  fireEvent.click(screen.getByRole('checkbox', { name: 'Ann Lee' }));
  expect(onToggle).toHaveBeenCalledWith(1);
  fireEvent.click(screen.getByRole('button', { name: 'Work' }));
  expect(onCircleClick).toHaveBeenCalledWith('Work');
  expect(screen.getByRole('link', { name: 'Ann Lee' })).toHaveAttribute('href', '/contacts/1');
  const controls = 'a, button, input, [role="button"]';
  expect(container.querySelector(`:is(${controls}) :is(${controls.replace(', input', '')})`)).toBeNull();
  expect(container.querySelector('a input, [role="button"] input')).toBeNull();
});

test('a selected contact is checked', () => {
  renderRow({ selected: true });
  expect(screen.getByRole('checkbox', { name: 'Ann Lee' })).toBeChecked();
});

test('the tick shows on hover only where there is a pointer to hover with', () => {
  renderRow();
  const css = [...document.querySelectorAll('style')].map(s => s.textContent).join('');
  expect(css).toMatch(/@media \(hover: hover\)\{[^{}]*:hover \.tick\{opacity:1;\}/);
  expect(css.replace(/@media \(hover: hover\)\{[^{}]*\{[^{}]*\}\}/g, '')).not.toMatch(/:hover \.tick/);
});

test.each([[true, '1'], [false, '0']])('the date is pushed to the right edge (compact: %s)', (compact, grow) => {
  renderRow({ compact });
  const line = screen.getByText('Updated 04.03.2026').parentElement!;
  expect(getComputedStyle(line).flexGrow || '0').toBe(grow);
});

test('a circle chip carries the colour of its circle', () => {
  renderRow({ colors: new Map([['family', '#ff0000']]) });
  expect(screen.getByRole('button', { name: 'Family' }).querySelector('.MuiChip-icon')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Work' }).querySelector('.MuiChip-icon')).not.toBeInTheDocument();
});

test('a row shows a phone number spaced as the server gives it', () => {
  renderRow({ contact: { ...ann, phones: [{ ...value('+33612345678'), display: '+33 6 12 34 56 78' }] } as never });
  expect(screen.getByText('+33 6 12 34 56 78')).toBeInTheDocument();
});
