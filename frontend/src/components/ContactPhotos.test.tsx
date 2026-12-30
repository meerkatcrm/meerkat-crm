import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import ContactPhotos from './ContactPhotos';
import * as api from '../api/images';

vi.mock('../api/images', async (original) => ({
  ...(await original<typeof api>()),
  getContactImages: vi.fn(),
  saveImages: vi.fn(),
  deleteImage: vi.fn(),
}));
vi.mock('../hooks/useImmichConnection', () => ({ useImmichConnection: () => ({ data: undefined }) }));

const mocked = vi.mocked(api);
const shared = { image_id: 9, type: 'activity' as const, id: 4, title: 'Dinner', date: '2026-05-02T00:00:00Z' };
const onPhotoChange = vi.fn();

beforeEach(async () => {
  vi.resetAllMocks();
  await i18n.changeLanguage('en');
  mocked.getContactImages.mockResolvedValue({ image_ids: [1, 2, 3], profile_image_id: 2, shared: [shared] });
});
afterEach(cleanup);

// The listener is added in an effect, which may still be pending when the photos appear.
const paste = async (files: File[]) => {
  await act(async () => {});
  fireEvent.paste(document.body, { clipboardData: { files } });
};

const show = (photo = 'a_photo.jpg') =>
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <ContactPhotos contactId={7} photo={photo} photoSrc={photo && 'blob:profile'} onPhotoChange={onPhotoChange} />
      </DateFormatProvider>
    </I18nextProvider>
  );

test('shows the photos, which one is the profile picture, and those of notes and activities', async () => {
  show();
  expect(await screen.findByRole('button', { name: /^Profile picture.*\(2\)/ })).toHaveAttribute('aria-pressed', 'true');
  expect(screen.getAllByRole('button', { name: /^Use as profile picture/ })).toHaveLength(2);
  expect(screen.queryByText('Current profile picture')).toBeNull();

  fireEvent.click(screen.getByRole('button', { name: /^Dinner/ }));
  expect(screen.getByRole('dialog')).toHaveTextContent('Dinner');
});

test('added photos are saved after the ones already there', async () => {
  show();
  await screen.findByRole('button', { name: 'Image 1' });
  const file = new File(['x'], 'a.jpg', { type: 'image/jpeg' });
  await paste([file]);
  await waitFor(() => expect(mocked.saveImages).toHaveBeenCalledWith('contacts', 7, [1, 2, 3, file], [1, 2, 3]));
  expect(mocked.getContactImages).toHaveBeenCalledTimes(2);
});

test('a failed change says so and shows what the server has', async () => {
  show();
  mocked.saveImages.mockRejectedValue(new TypeError('Failed to fetch'));
  fireEvent.click(await screen.findByRole('button', { name: 'Move image 1 back' }));
  expect(await screen.findByText('The photos could not be saved completely.')).toBeInTheDocument();
  expect(mocked.saveImages).toHaveBeenCalledWith('contacts', 7, [2, 1, 3], [1, 2, 3]);
  await waitFor(() => expect(screen.getByRole('button', { name: /^Profile picture.*\(2\)/ })).toBeEnabled());
});

test('deleting the profile picture asks, says what goes with it, and clears the avatar', async () => {
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Remove image 2' }));
  expect(await screen.findByText(/It is the profile picture/)).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
  await waitFor(() => expect(onPhotoChange).toHaveBeenCalledWith(''));
  expect(mocked.deleteImage).toHaveBeenCalledWith(2);
});

test('a profile picture that is none of the photos is shown on its own', async () => {
  mocked.getContactImages.mockResolvedValue({ image_ids: [], profile_image_id: null, shared: [] });
  show();
  expect(await screen.findByText('Current profile picture')).toBeInTheDocument();
  cleanup();

  show('');
  expect(await screen.findByText(/^No photos yet/)).toBeInTheDocument();
});

test.each([
  { save: 'works', message: 'At most 50 images fit here.' },
  { save: 'fails', message: 'The photos could not be saved completely.' },
])('photos beyond the limit, when the save $save: $message', async ({ save, message }) => {
  mocked.getContactImages.mockResolvedValue({
    image_ids: Array.from({ length: 49 }, (_, i) => i + 1),
    profile_image_id: null,
    shared: [],
  });
  if (save === 'fails') mocked.saveImages.mockRejectedValue(new TypeError('Failed to fetch'));
  show('');
  await screen.findByRole('button', { name: 'Image 1' });
  const files = ['a', 'b'].map((name) => new File([name], name, { type: 'image/jpeg' }));
  await paste(files);
  // The limit is named only once the save is over, so wait for that.
  await waitFor(() => expect(screen.getByRole('button', { name: 'Remove image 1' })).toBeEnabled());
  expect(await screen.findByText(message)).toBeInTheDocument();
  expect(screen.getAllByRole('alert')).toHaveLength(1);
});
