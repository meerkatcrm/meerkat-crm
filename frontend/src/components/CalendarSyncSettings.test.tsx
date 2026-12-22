import { test, expect, vi, afterEach } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import { DateFormatProvider } from '../DateFormatProvider';
import CalendarSyncSettings from './CalendarSyncSettings';
import * as calendarsApi from '../api/calendars';

vi.mock('../api/calendars');
afterEach(cleanup);

test('a calendar whose sync failed says why, in view', async () => {
  vi.mocked(calendarsApi.getCalendarSubscriptions).mockResolvedValue([
    {
      id: 1, name: 'Work', url: 'https://example.com/page', username: '', has_password: false,
      sync_enabled: true, past_days: 5, future_days: 10,
      last_synced_at: '2026-12-22T10:00:00Z', last_sync_status: 'error',
      last_sync_error: 'calendar returned data that could not be parsed',
    },
  ] as never);
  render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>
        <CalendarSyncSettings />
      </DateFormatProvider>
    </I18nextProvider>
  );
  expect(await screen.findByText('Sync failed')).toBeInTheDocument();
  expect(screen.getByText('calendar returned data that could not be parsed')).toBeVisible();
});
