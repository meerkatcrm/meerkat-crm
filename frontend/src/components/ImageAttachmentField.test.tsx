import { test, expect, vi, afterEach, beforeAll } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import ImageAttachmentField from './ImageAttachmentField';
import { ImageChange } from '../api/itemImages';

// No Immich connection unless a test sets one.
const immich = vi.hoisted(() => ({ connection: null as { connected: boolean } | null }));
vi.mock('../hooks/useImmichConnection', () => ({ useImmichConnection: () => ({ data: immich.connection }) }));
vi.mock('./ImmichPhotoDialog', () => ({
  default: (props: { open: boolean; from?: string; to?: string; contactId?: number; onPick: (file: File) => void }) =>
    props.open ? (
      <>
        <button onClick={() => props.onPick(immichFile)}>{`photos of ${props.from} and contact ${props.contactId}`}</button>
        <span data-testid="immich-to">{props.to ?? 'none'}</span>
      </>
    ) : null,
}));
const immichFile = new File(['x'], 'immich.jpg', { type: 'image/jpeg' });

beforeAll(() => {
  // jsdom has no object URLs.
  URL.createObjectURL = vi.fn(() => 'blob:preview');
  URL.revokeObjectURL = vi.fn();
});
afterEach(() => {
  cleanup();
  immich.connection = null;
});

function renderField(props: { id?: number; image?: string; value: ImageChange; onChange?: (v: ImageChange) => void; date?: string; endDate?: string; contactId?: number }) {
  const onChange = props.onChange ?? vi.fn();
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <ImageAttachmentField type="notes" {...props} onChange={onChange} />
      </DateFormatProvider>
    </I18nextProvider>
  );
  return onChange;
}

const file = new File(['x'], 'card.jpg', { type: 'image/jpeg' });

test('without an image only offers to attach one, and picking a file stages it', () => {
  const onChange = renderField({ value: undefined });
  expect(screen.queryByRole('button', { name: 'Remove image' })).toBeNull();
  expect(screen.queryByRole('img')).toBeNull();

  fireEvent.change(screen.getByText('Attach image').querySelector('input')!, { target: { files: [file] } });
  expect(onChange).toHaveBeenCalledWith(file);
});

test('a staged file is previewed before it is uploaded', () => {
  renderField({ value: file });
  expect(screen.getByRole('img')).toHaveAttribute('src', 'blob:preview');
  expect(screen.getByText('Replace image')).toBeInTheDocument();
});

test('the saved image is shown and removing it stages a delete', () => {
  const onChange = renderField({ id: 4, image: 'abc_image.jpg', value: undefined });
  expect(screen.getByRole('button', { name: 'Attached image' }).getAttribute('src')).toContain('/notes/4/image?v=abc_image.jpg');

  fireEvent.click(screen.getByRole('button', { name: 'Remove image' }));
  expect(onChange).toHaveBeenCalledWith(null);
});

test('once removed, the saved image is no longer shown', () => {
  renderField({ id: 4, image: 'abc_image.jpg', value: null });
  expect(screen.queryByRole('button', { name: 'Attached image' })).toBeNull();
  expect(screen.getByText('Attach image')).toBeInTheDocument();
});

test('removing a newly picked file when nothing was saved just drops it', () => {
  const onChange = renderField({ value: file });
  fireEvent.click(screen.getByRole('button', { name: 'Remove image' }));
  expect(onChange).toHaveBeenCalledWith(undefined);
});

test('the saved image opens full size from the keyboard', () => {
  renderField({ id: 4, image: 'abc_image.jpg', value: undefined });
  fireEvent.keyDown(screen.getByRole('button', { name: 'Attached image' }), { key: 'Enter' });
  expect(screen.getByRole('dialog')).toBeInTheDocument();
});

test('removing a replacement brings back the saved image instead of deleting it', () => {
  const onChange = renderField({ id: 4, image: 'abc_image.jpg', value: file });
  fireEvent.click(screen.getByRole('button', { name: 'Remove image' }));
  expect(onChange).toHaveBeenCalledWith(undefined);
});

test('a file the browser cannot preview is named instead of shown as a broken image', () => {
  const heic = new File(['x'], 'party.heic', { type: 'image/heic' });
  renderField({ value: heic });
  fireEvent.error(screen.getByRole('img'));

  expect(screen.queryByRole('img')).toBeNull();
  expect(screen.getByText(/party\.heic \(no preview in this browser/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Remove image' })).toBeInTheDocument();
});

test('in demo mode the saved image is shown without controls, and nothing without one', () => {
  localStorage.setItem('user_info', JSON.stringify({ user_id: 1, username: 'demo', is_admin: false, demo_mode: true }));
  try {
    renderField({ id: 5, image: 'a_image.jpg', value: undefined });
    expect(screen.getByRole('button', { name: 'Attached image' })).toBeInTheDocument();
    expect(screen.queryByText('Replace image')).toBeNull();
    expect(screen.queryByText('Remove image')).toBeNull();
    cleanup();

    renderField({ value: undefined });
    expect(screen.queryByText('Attach image')).toBeNull();
  } finally {
    localStorage.clear();
  }
});

test('with an Immich connection a photo from there is staged like a file, narrowed to the date and contact', () => {
  renderField({ value: undefined });
  expect(screen.queryByText('Choose from Immich')).toBeNull();
  cleanup();

  immich.connection = { connected: true };
  const onChange = renderField({ value: undefined, date: '2024-05-02', contactId: 7 });
  fireEvent.click(screen.getByText('Choose from Immich'));
  fireEvent.click(screen.getByText('photos of 2024-05-02 and contact 7'));
  expect(onChange).toHaveBeenCalledWith(immichFile);
});

test('an end date before the date is not passed on to the Immich photos', () => {
  immich.connection = { connected: true };
  renderField({ value: undefined, date: '2024-05-02', endDate: '2024-05-01' });
  fireEvent.click(screen.getByText('Choose from Immich'));
  expect(screen.getByTestId('immich-to')).toHaveTextContent('none');
  cleanup();

  renderField({ value: undefined, date: '2024-05-02', endDate: '2024-05-04' });
  fireEvent.click(screen.getByText('Choose from Immich'));
  expect(screen.getByTestId('immich-to')).toHaveTextContent('2024-05-04');
});
