import { test, expect, vi, beforeEach, afterEach } from 'vitest';
import { renderHook, act } from '@testing-library/react';
import { useContactDialogs } from './useContactDialogs';
import * as notesApi from '../api/notes';
import * as activitiesApi from '../api/activities';
import * as itemImagesApi from '../api/itemImages';
import type { Note } from '../api/notes';
import type { Activity } from '../api/activities';

vi.mock('../api/notes');
vi.mock('../api/activities');
vi.mock('../api/itemImages');

const notes = vi.mocked(notesApi);
const activities = vi.mocked(activitiesApi);
const activity = { title: 'Lunch', description: 'Pizza', location: 'Berlin', date: '2026-04-01', end_date: '2026-04-03T00:00:00.000Z', contact_ids: [1, 2] };

const quietLogs = () => vi.spyOn(console, 'error').mockImplementation(() => {});

function setup() {
  const onRefresh = vi.fn().mockResolvedValue(undefined);
  const showError = vi.fn();
  const { result } = renderHook(() => useContactDialogs('12', onRefresh, { showError }));
  return { result, onRefresh, showError };
}

beforeEach(() => {
  vi.resetAllMocks();
});

afterEach(() => {
  vi.restoreAllMocks();
});

test('dialog flags start closed and toggle independently', () => {
  const { result } = setup();
  expect(result.current.noteDialogOpen).toBe(false);
  expect(result.current.activityDialogOpen).toBe(false);
  act(() => result.current.setNoteDialogOpen(true));
  expect(result.current.noteDialogOpen).toBe(true);
  expect(result.current.activityDialogOpen).toBe(false);
  act(() => result.current.setActivityDialogOpen(true));
  expect(result.current.activityDialogOpen).toBe(true);
});

test('saving a note converts the date and numeric contact id, then refreshes', async () => {
  const { result, onRefresh } = setup();
  await act(() => result.current.handleSaveNote('Hello', '2026-03-15'));
  expect(notes.createNote).toHaveBeenCalledWith('12', {
    content: 'Hello',
    date: '2026-03-15T00:00:00.000Z',
    contact_id: 12,
  });
  expect(onRefresh).toHaveBeenCalledTimes(1);
});

test('without a contact id a note is not saved', async () => {
  const onRefresh = vi.fn().mockResolvedValue(undefined);
  const { result } = renderHook(() => useContactDialogs(undefined, onRefresh));
  await act(() => result.current.handleSaveNote('Hello', '2026-03-15'));
  expect(notes.createNote).not.toHaveBeenCalled();
  expect(onRefresh).not.toHaveBeenCalled();
});

// The dialog shows the reason at the form, so no toast is raised on top of it.
test('a failed note save rethrows the error for the dialog to show', async () => {
  quietLogs();
  notes.createNote.mockRejectedValue(new Error('boom'));
  const { result, onRefresh, showError } = setup();
  await act(async () => {
    await expect(result.current.handleSaveNote('Hello', '2026-03-15')).rejects.toThrow('boom');
  });
  expect(showError).not.toHaveBeenCalled();
  expect(onRefresh).not.toHaveBeenCalled();
});

test('an unparseable note date is rejected and never reaches the API', async () => {
  quietLogs();
  const { result, showError } = setup();
  await act(async () => {
    await expect(result.current.handleSaveNote('Hello', 'not-a-date')).rejects.toThrow();
  });
  expect(notes.createNote).not.toHaveBeenCalled();
  expect(showError).not.toHaveBeenCalled();
});

test('saving an activity converts the date and refreshes', async () => {
  const { result, onRefresh } = setup();
  await act(() => result.current.handleSaveActivity(activity));
  expect(activities.createActivity).toHaveBeenCalledWith({ ...activity, date: '2026-04-01T00:00:00.000Z' });
  expect(onRefresh).toHaveBeenCalledTimes(1);
});

// The dialog shows the reason at the form, so no toast is raised on top of it.
test('a failed activity save rethrows the error for the dialog to show', async () => {
  quietLogs();
  activities.createActivity.mockRejectedValue(new Error('boom'));
  const { result, onRefresh, showError } = setup();
  await act(async () => {
    await expect(result.current.handleSaveActivity(activity)).rejects.toThrow('boom');
  });
  expect(showError).not.toHaveBeenCalled();
  expect(onRefresh).not.toHaveBeenCalled();
});

test('an image chosen in the add dialogs is uploaded to the created note or activity', async () => {
  const { result, onRefresh } = setup();
  const itemImages = vi.mocked(itemImagesApi);
  const file = new File(['x'], 'card.jpg', { type: 'image/jpeg' });
  notes.createNote.mockResolvedValue({ ID: 7 } as Note);
  activities.createActivity.mockResolvedValue({ ID: 8 } as Activity);
  itemImages.uploadItemImage.mockResolvedValue(undefined);

  await act(() => result.current.handleSaveNote('Hello', '2026-03-15', file));
  await act(() => result.current.handleSaveActivity(activity, file));

  expect(itemImages.uploadItemImage).toHaveBeenCalledWith('notes', 7, file);
  expect(itemImages.uploadItemImage).toHaveBeenCalledWith('activities', 8, file);
  expect(onRefresh).toHaveBeenCalledTimes(2);
});

test('without an image nothing is uploaded', async () => {
  const { result } = setup();
  notes.createNote.mockResolvedValue({ ID: 7 } as Note);
  await act(() => result.current.handleSaveNote('Hello', '2026-03-15'));
  expect(vi.mocked(itemImagesApi).uploadItemImage).not.toHaveBeenCalled();
});

test('a failed image upload is reported but does not fail the save, so the dialog does not retry the create', async () => {
  const { result, onRefresh, showError } = setup();
  quietLogs();
  notes.createNote.mockResolvedValue({ ID: 7 } as Note);
  vi.mocked(itemImagesApi).uploadItemImage.mockRejectedValue(new Error('too large'));

  await act(() => result.current.handleSaveNote('Hello', '2026-03-15', new File(['x'], 'a.jpg')));

  expect(showError).toHaveBeenCalled();
  expect(onRefresh).toHaveBeenCalledTimes(1);
  expect(notes.createNote).toHaveBeenCalledTimes(1);
});

test('adding the contact to existing activities refreshes; a failure is left to the dialog', async () => {
  quietLogs();
  const { result, onRefresh, showError } = setup();
  await act(() => result.current.handleAddToActivities([3, 4]));
  expect(activities.addContactToActivities).toHaveBeenCalledWith('12', [3, 4]);
  expect(onRefresh).toHaveBeenCalledTimes(1);

  activities.addContactToActivities.mockRejectedValue(new Error('boom'));
  await act(async () => {
    await expect(result.current.handleAddToActivities([3])).rejects.toThrow('boom');
  });
  expect(showError).not.toHaveBeenCalled();
  expect(onRefresh).toHaveBeenCalledTimes(1);
});
