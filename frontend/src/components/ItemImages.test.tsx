import { test, expect, afterEach } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import ItemImages from './ItemImages';

afterEach(cleanup);

const show = (ids?: number[]) =>
  render(
    <I18nextProvider i18n={i18n}>
      <ItemImages ids={ids} />
    </I18nextProvider>
  );
const thumbnail = (name: string) => screen.getByRole('button', { name }).querySelector('img')!;

test('renders nothing without images', () => {
  show([]);
  expect(screen.queryByRole('button')).toBeNull();
});

test('thumbnails open full size; arrows go round', () => {
  show([3, 4, 5]);
  expect(thumbnail('Image 2').getAttribute('src')).toContain('/images/4?thumbnail=true');

  fireEvent.click(screen.getByRole('button', { name: 'Image 2' }));
  const shown = () => screen.getByRole('dialog').querySelector('img')!.getAttribute('src');
  expect(shown()).toMatch(/\/images\/4$/);
  fireEvent.click(screen.getByRole('button', { name: 'Next image' }));
  expect(shown()).toMatch(/\/images\/5$/);
  fireEvent.keyDown(screen.getByRole('dialog'), { key: 'ArrowRight' });
  expect(shown()).toMatch(/\/images\/3$/);
  expect(screen.getByText('1 / 3')).toBeInTheDocument();
});

test('a swipe goes to the next image, a second finger does not', () => {
  show([3, 4]);
  fireEvent.click(screen.getByRole('button', { name: 'Image 1' }));
  const image = screen.getByRole('dialog').querySelector('img')!;
  fireEvent.touchStart(image, { touches: [{ clientX: 200, clientY: 0 }, { clientX: 0, clientY: 0 }] });
  fireEvent.touchEnd(image, { changedTouches: [{ clientX: 50, clientY: 0 }] });
  expect(screen.getByText('1 / 2')).toBeInTheDocument();
  fireEvent.touchStart(image, { touches: [{ clientX: 200, clientY: 0 }] });
  fireEvent.touchEnd(image, { changedTouches: [{ clientX: 50, clientY: 10 }] });
  expect(screen.getByText('2 / 2')).toBeInTheDocument();
});

test('many images are cut short with the number of the others', () => {
  show([1, 2, 3, 4, 5, 6, 7, 8]);
  expect(screen.getAllByRole('button')).toHaveLength(6);
  expect(screen.getByText('+2')).toBeInTheDocument();
});

test('an image that fails to load is hidden instead of shown broken', () => {
  show([3]);
  fireEvent.error(thumbnail('Attached image'));
  expect(screen.queryByRole('button')).toBeNull();
});
