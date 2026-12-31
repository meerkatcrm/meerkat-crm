import { test, expect, vi, afterEach, beforeAll } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import ImageAttachmentField from './ImageAttachmentField';
import { StagedImage } from '../api/images';

// No Immich connection unless a test sets one.
const immich = vi.hoisted(() => ({ connection: null as { connected: boolean } | null }));
vi.mock('../hooks/useImmichConnection', () => ({ useImmichConnection: () => ({ data: immich.connection }) }));
vi.mock('./ImmichPhotoDialog', () => ({
  default: (props: { open: boolean; from?: string; to?: string; contactId?: number; onPick: (files: File[]) => void }) =>
    props.open ? (
      <>
        <button onClick={() => props.onPick([immichFile])}>{`photos of ${props.from} and contact ${props.contactId}`}</button>
        <span data-testid="immich-to">{props.to ?? 'none'}</span>
      </>
    ) : null,
}));
const immichFile = new File(['x'], 'immich.jpg', { type: 'image/jpeg' });

beforeAll(() => {
  // jsdom has no object URLs.
  URL.createObjectURL = vi.fn((f) => `blob:${(f as File).name}`);
  URL.revokeObjectURL = vi.fn();
});
afterEach(() => {
  cleanup();
  immich.connection = null;
});

function renderField(value: StagedImage[], props: { date?: string; endDate?: string; contactId?: number } = {}) {
  const onChange = vi.fn();
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <ImageAttachmentField value={value} {...props} onChange={onChange} />
      </DateFormatProvider>
    </I18nextProvider>
  );
  return onChange;
}

const file = (name: string, type = 'image/jpeg') => new File(['x'], name, { type });
const input = () => screen.getByText('Add images').querySelector('input')!;
const picture = (name: string) => screen.getByRole('button', { name }).querySelector('img')!;

test('several files can be picked at once, and join the images already there', () => {
  const [a, b] = [file('a.jpg'), file('b.jpg')];
  const onChange = renderField([4]);
  expect(input()).toHaveAttribute('multiple');
  fireEvent.change(input(), { target: { files: [a, b] } });
  expect(onChange).toHaveBeenCalledWith([4, a, b]);
});

test('saved and new images are shown in order, and can be moved and removed', () => {
  const a = file('a.jpg');
  const onChange = renderField([4, a, 5]);
  expect(picture('Image 1').getAttribute('src')).toContain('/images/4?thumbnail=true');
  expect(picture('Image 2')).toHaveAttribute('src', 'blob:a.jpg');

  fireEvent.click(screen.getByRole('button', { name: 'Move image 2 forward' }));
  expect(onChange).toHaveBeenLastCalledWith([a, 4, 5]);
  fireEvent.click(screen.getByRole('button', { name: 'Move image 2 back' }));
  expect(onChange).toHaveBeenLastCalledWith([4, 5, a]);
  fireEvent.click(screen.getByRole('button', { name: 'Remove image 1' }));
  expect(onChange).toHaveBeenLastCalledWith([a, 5]);
  expect(screen.getByRole('button', { name: 'Move image 1 forward' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Move image 3 back' })).toBeDisabled();
});

test('dropped and pasted images are added; other files and text are not', () => {
  const a = file('a.jpg');
  const heic = file('phone.HEIC', '');
  const onChange = renderField([]);
  fireEvent.drop(screen.getByText('Add images'), { dataTransfer: { files: [a, file('b.pdf', 'application/pdf'), heic] } });
  expect(onChange).toHaveBeenLastCalledWith([a, heic]);
  fireEvent.paste(document.body, { clipboardData: { files: [a] } });
  expect(onChange).toHaveBeenLastCalledWith([a]);
  fireEvent.paste(document.body, { clipboardData: { files: [] } });
  expect(onChange).toHaveBeenCalledTimes(2);
});

test('images beyond the limit are left out, and the field says so', () => {
  const saved = Array.from({ length: 19 }, (_, i) => i + 1);
  const [a, b] = [file('a.jpg'), file('b.jpg')];
  const onChange = renderField(saved);
  fireEvent.change(input(), { target: { files: [a, b] } });
  expect(onChange).toHaveBeenCalledWith([...saved, a]);
  expect(screen.getByRole('alert')).toHaveTextContent('At most 20 images');
});

test('an image opens full size', () => {
  renderField([4, file('a.jpg')]);
  fireEvent.click(screen.getByRole('button', { name: 'Image 2' }));
  expect(screen.getByRole('dialog').querySelector('img')).toHaveAttribute('src', 'blob:a.jpg');
});

test('a file the browser cannot preview is named instead of shown as a broken image', () => {
  renderField([file('party.heic', 'image/heic')]);
  fireEvent.error(picture('Image 1'));
  expect(screen.getByText(/party\.heic \(no preview in this browser/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Remove image 1' })).toBeInTheDocument();
});

test('a saved image that does not load says so and can still be removed', () => {
  const onChange = renderField([4, 5]);
  fireEvent.error(picture('Image 1'));
  expect(screen.getByText('This image could not be loaded.')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Image 1' })).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Remove image 1' }));
  expect(onChange).toHaveBeenCalledWith([5]);
});

test('in demo mode the saved images are shown without controls', () => {
  localStorage.setItem('user_info', JSON.stringify({ user_id: 1, username: 'demo', is_admin: false, demo_mode: true }));
  try {
    renderField([5]);
    expect(screen.getByRole('button', { name: 'Attached image' })).toBeInTheDocument();
    expect(screen.queryByText('Add images')).toBeNull();
    expect(screen.queryByRole('button', { name: /Remove/ })).toBeNull();
  } finally {
    localStorage.clear();
  }
});

test('with an Immich connection photos from there are staged like files, narrowed to the date and contact', () => {
  renderField([]);
  expect(screen.queryByText('Choose from Immich')).toBeNull();
  cleanup();

  immich.connection = { connected: true };
  const onChange = renderField([4], { date: '2024-05-02', contactId: 7 });
  fireEvent.click(screen.getByText('Choose from Immich'));
  fireEvent.click(screen.getByText('photos of 2024-05-02 and contact 7'));
  expect(onChange).toHaveBeenCalledWith([4, immichFile]);
});

test('an end date before the date is not passed on to the Immich photos', () => {
  immich.connection = { connected: true };
  renderField([], { date: '2024-05-02', endDate: '2024-05-01' });
  fireEvent.click(screen.getByText('Choose from Immich'));
  expect(screen.getByTestId('immich-to')).toHaveTextContent('none');
  cleanup();

  renderField([], { date: '2024-05-02', endDate: '2024-05-04' });
  fireEvent.click(screen.getByText('Choose from Immich'));
  expect(screen.getByTestId('immich-to')).toHaveTextContent('2024-05-04');
});
