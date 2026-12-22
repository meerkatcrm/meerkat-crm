import { test, expect, vi, afterEach } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import AddNoteDialog from './AddNoteDialog';
import { ApiError } from '../api/client';

afterEach(cleanup);

function saveFailingWith(error: unknown) {
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <AddNoteDialog open onClose={vi.fn()} onSave={vi.fn().mockRejectedValue(error)} />
      </DateFormatProvider>
    </I18nextProvider>
  );
  fireEvent.change(screen.getAllByRole('textbox')[0], { target: { value: 'Hello' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
}

test('a note the server refuses says why, in the dialog', async () => {
  saveFailingWith(
    new ApiError('Request validation failed', 'VALIDATION_ERROR', 400, { content: 'content must be at most 5000 characters' })
  );
  expect(await screen.findByText('Text is too long (maximum 5000 characters).')).toBeInTheDocument();
});

test('a save that fails for another reason keeps the general message', async () => {
  saveFailingWith(new Error('boom'));
  expect(await screen.findByText('Failed to save note')).toBeInTheDocument();
});
