import { StrictMode } from 'react';
import { test, expect, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor, cleanup } from '@testing-library/react';
import AddCircleButton from './AddCircleButton';
import { getCircleContacts, getCircles } from '../api/contacts';

vi.mock('../api/contacts', () => ({ getCircles: vi.fn(), getCircleContacts: vi.fn() }));

afterEach(cleanup);

// StrictMode is what the app renders in; it mounts every effect twice in development.
test('picking a circle hands over its contacts and reports loading meanwhile', async () => {
  const kids = [{ ID: 1 }, { ID: 2 }];
  vi.mocked(getCircles).mockResolvedValue(['Kids']);
  vi.mocked(getCircleContacts).mockResolvedValue(kids as never);
  const onAdd = vi.fn();
  const onLoadingChange = vi.fn();
  render(<StrictMode><AddCircleButton onAdd={onAdd} onLoadingChange={onLoadingChange} /></StrictMode>);

  fireEvent.click(await screen.findByRole('button'));
  fireEvent.click(await screen.findByText('Kids'));

  await waitFor(() => expect(onAdd).toHaveBeenCalledWith(kids));
  expect(onLoadingChange).toHaveBeenCalledWith(true);
  await waitFor(() => expect(onLoadingChange).toHaveBeenLastCalledWith(false));
});
