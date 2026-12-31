import { test, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, screen, fireEvent, cleanup, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import ImmichPhotoDialog from './ImmichPhotoDialog';

const api = vi.hoisted(() => ({
  getImmichPhotos: vi.fn(),
  fetchImmichPhoto: vi.fn(),
  immichPhotoUrl: (id: string) => `/photo/${id}`,
}));
vi.mock('../api/immich', () => api);

const photo = (id: string) => ({ id, file_name: `${id}.jpg`, taken_on: '2024-05-02' });
const onPick = vi.fn();
const onClose = vi.fn();

beforeEach(() => {
  i18n.changeLanguage('en');
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function dialog(props: { open: boolean; from?: string; to?: string; contactId?: number }) {
  return (
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <ImmichPhotoDialog onClose={onClose} onPick={onPick} max={2} {...props} />
      </DateFormatProvider>
    </I18nextProvider>
  );
}

function renderDialog(props: { from?: string; to?: string; contactId?: number }) {
  render(dialog({ open: true, ...props }));
}

test('lists the photos of the day first, and the chosen ones are handed over as files', async () => {
  api.getImmichPhotos.mockResolvedValue({ photos: [photo('a'), photo('b'), photo('c')], next_page: 0, unlinked: false });
  api.fetchImmichPhoto.mockImplementation(async (p: { file_name: string }) => new File(['x'], p.file_name));
  renderDialog({ from: '2024-05-02', contactId: 7 });

  fireEvent.click(await screen.findByRole('button', { name: 'a.jpg' }));
  expect(api.getImmichPhotos).toHaveBeenCalledWith({ from: '2024-05-02', to: undefined }, 1);
  fireEvent.click(screen.getByRole('button', { name: 'c.jpg' }));
  expect(screen.getByRole('button', { name: 'c.jpg' })).toHaveAttribute('aria-pressed', 'true');
  expect(screen.getByRole('button', { name: 'b.jpg' })).toBeDisabled();
  fireEvent.click(screen.getByRole('button', { name: 'Add (2)' }));
  await waitFor(() => expect(onPick).toHaveBeenCalled());
  expect(onPick.mock.calls[0][0].map((f: File) => f.name)).toEqual(['a.jpg', 'c.jpg']);
  expect(onClose).toHaveBeenCalled();
});

test('switches to the photos of the contact and tells when the contact is not linked', async () => {
  api.getImmichPhotos.mockResolvedValue({ photos: [photo('a')], next_page: 0, unlinked: false });
  renderDialog({ from: '2024-05-02', contactId: 7 });
  await screen.findByRole('button', { name: 'a.jpg' });

  api.getImmichPhotos.mockResolvedValue({ photos: [], next_page: 0, unlinked: true });
  fireEvent.click(screen.getByRole('button', { name: 'Of this contact' }));
  expect(await screen.findByText(/not linked to an Immich person/)).toBeInTheDocument();
  expect(api.getImmichPhotos).toHaveBeenLastCalledWith({ contactId: 7 }, 1);
  expect(screen.queryByRole('button', { name: 'a.jpg' })).toBeNull();
});

test('without a date or contact shows the latest photos, and loads more of them', async () => {
  api.getImmichPhotos.mockResolvedValueOnce({ photos: [photo('a')], next_page: 2, unlinked: false });
  api.getImmichPhotos.mockResolvedValueOnce({ photos: [photo('b')], next_page: 0, unlinked: false });
  renderDialog({});
  expect(screen.queryByRole('button', { name: 'Latest' })).toBeNull();

  fireEvent.click(await screen.findByRole('button', { name: 'Load more' }));
  expect(await screen.findByRole('button', { name: 'b.jpg' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'a.jpg' })).toBeInTheDocument();
  expect(api.getImmichPhotos).toHaveBeenLastCalledWith({}, 2);
  expect(screen.queryByRole('button', { name: 'Load more' })).toBeNull();
});

test('shows what Immich refused', async () => {
  api.getImmichPhotos.mockRejectedValue(new Error('the API key may not read photos'));
  renderDialog({});
  expect(await screen.findByText('the API key may not read photos')).toBeInTheDocument();
  expect(screen.queryByText('No photos found.')).toBeNull();
});

test('an answer that arrives after the filter changed is dropped', async () => {
  api.getImmichPhotos.mockResolvedValueOnce({ photos: [photo('a')], next_page: 2, unlinked: false });
  renderDialog({ from: '2024-05-02', contactId: 7 });
  let answerMore: (value: unknown) => void = () => {};
  api.getImmichPhotos.mockReturnValueOnce(new Promise((resolve) => (answerMore = resolve)));
  fireEvent.click(await screen.findByRole('button', { name: 'Load more' }));

  api.getImmichPhotos.mockResolvedValueOnce({ photos: [photo('c')], next_page: 0, unlinked: false });
  fireEvent.click(screen.getByRole('button', { name: 'Of this contact' }));
  await screen.findByRole('button', { name: 'c.jpg' });
  answerMore({ photos: [photo('b')], next_page: 0, unlinked: false });
  await waitFor(() => expect(screen.queryByRole('progressbar')).toBeNull());
  expect(screen.queryByRole('button', { name: 'b.jpg' })).toBeNull();
});

test('a photo that arrives after the dialog was closed is not attached', async () => {
  api.getImmichPhotos.mockResolvedValue({ photos: [photo('a')], next_page: 0, unlinked: false });
  let answer: (file: File) => void = () => {};
  api.fetchImmichPhoto.mockReturnValue(new Promise((resolve) => (answer = resolve)));
  const { rerender } = render(dialog({ open: true }));
  fireEvent.click(await screen.findByRole('button', { name: 'a.jpg' }));
  fireEvent.click(screen.getByRole('button', { name: 'Add (1)' }));

  rerender(dialog({ open: false }));
  answer(new File(['x'], 'a.jpg'));
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(onPick).not.toHaveBeenCalled();
});

test('an empty page with more to come offers to load more, not that there are no photos', async () => {
  api.getImmichPhotos.mockResolvedValue({ photos: [], next_page: 6, unlinked: false });
  renderDialog({ from: '2024-05-02' });
  expect(await screen.findByRole('button', { name: 'Load more' })).toBeInTheDocument();
  expect(screen.queryByText('No photos found.')).toBeNull();
});

test('a photo whose picture cannot be loaded is shown by its file name and can still be chosen', async () => {
  api.getImmichPhotos.mockResolvedValue({ photos: [photo('a')], next_page: 0, unlinked: false });
  renderDialog({});
  fireEvent.error(await screen.findByRole('img', { name: 'a.jpg' }));
  expect(screen.queryByRole('img')).toBeNull();
  expect(screen.getByRole('button', { name: 'a.jpg' })).toBeEnabled();
});
