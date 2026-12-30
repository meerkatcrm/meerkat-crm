import { test, expect, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, within, cleanup, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import ContactInformation from './ContactInformation';
import { resolveEnabledFields } from '../contactFields';
import { DateFormatProvider } from '../DateFormatProvider';

const baseProps = {
  editingField: null,
  validationError: '',
  editValue: '',
  onEditStart: vi.fn(),
  onEditCancel: vi.fn(),
  onEditSave: vi.fn(),
  onEditValueChange: vi.fn(),
  enabledFields: resolveEnabledFields(['is_deceased', 'birthday']),
};

afterEach(cleanup);

function renderWithI18n(ui: React.ReactElement) {
  return render(
    <I18nextProvider i18n={i18n}>
      <DateFormatProvider>{ui}</DateFormatProvider>
    </I18nextProvider>
  );
}

test('shows Deceased label and date when contact is deceased', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      contact={{ firstname: 'Jane', birthday: '1990-05-01', is_deceased: true, deceased_date: '2020-01-15' }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.getByText(/15\.01\.2020/)).toBeInTheDocument();
  // Age-at-death (29) is shown on both the Deceased row and the Birthday row
  // (which shows age-at-death, not age-as-of-today, for deceased contacts).
  expect(screen.getAllByText(/\(29 years old\)/)).toHaveLength(2);
});

test('birthday row shows age-at-death (not age-as-of-today) for a deceased contact', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      contact={{ firstname: 'Jane', birthday: '1990-05-01', is_deceased: true, deceased_date: '2020-01-15' }}
      onUpdateContact={vi.fn()}
    />
  );
  // Should not show today's age (would be much higher than 29).
  expect(screen.queryByText(/\(36 years old\)/)).not.toBeInTheDocument();
});

test('checking the Deceased checkbox and saving calls onUpdateContact with is_deceased true', async () => {
  const onUpdateContact = vi.fn().mockResolvedValue(undefined);
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      contact={{ firstname: 'Jane', is_deceased: false, deceased_date: '' }}
      onUpdateContact={onUpdateContact}
    />
  );

  const heartIcon = screen.getByTestId('HeartBrokenIcon');
  const deceasedField = heartIcon.closest('.MuiBox-root') as HTMLElement;
  fireEvent.click(within(deceasedField).getByLabelText('Edit'));
  fireEvent.click(screen.getByRole('checkbox', { name: /deceased/i }));
  fireEvent.click(screen.getByText('Save'));

  expect(onUpdateContact).toHaveBeenCalled();
  const [[partial]] = onUpdateContact.mock.calls;
  expect(partial.is_deceased).toBe(true);
});

test('a deceased contact without a date of death shows no running age', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      contact={{ firstname: 'Hilde', birthday: '1931-03-02', is_deceased: true, deceased_date: '' }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.queryByText(/years old/)).not.toBeInTheDocument();
});

test.each([
  ['Delete', 1],
  ['Keep', 0],
])('marking a contact deceased offers to delete their reminders: %s', async (choice, deleted) => {
  const onDeleteReminders = vi.fn().mockResolvedValue(undefined);
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      contact={{ firstname: 'Hilde', is_deceased: false, deceased_date: '' }}
      onUpdateContact={vi.fn().mockResolvedValue(undefined)}
      reminders={[
        { ID: 1, message: 'Visit or call Oma Hilde' },
        { ID: 2, message: 'Birthday' },
        { ID: 3, message: 'Done long ago', completed: true },
      ] as never}
      onDeleteReminders={onDeleteReminders}
    />
  );

  const deceasedField = screen.getByTestId('HeartBrokenIcon').closest('.MuiBox-root') as HTMLElement;
  fireEvent.click(within(deceasedField).getByLabelText('Edit'));
  fireEvent.click(screen.getByRole('checkbox', { name: /deceased/i }));
  fireEvent.click(screen.getByText('Save'));

  const dialog = await screen.findByRole('dialog');
  expect(dialog).toHaveTextContent('2 reminders are still set for this contact. Delete them?');
  fireEvent.click(within(dialog).getByRole('button', { name: choice }));
  await waitFor(() => expect(onDeleteReminders).toHaveBeenCalledTimes(deleted));
  // Only the open ones; the completed one stays.
  if (deleted) expect(onDeleteReminders.mock.calls[0][0].map((r: { ID: number }) => r.ID)).toEqual([1, 2]);
});

test('hideEmptyFields hides empty fields until "Show all fields" is clicked', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      enabledFields={resolveEnabledFields(['birthday', 'organization', 'job_title'])}
      hideEmptyFields
      contact={{ ID: 1, firstname: 'Jane', organization: 'Acme' }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.getByText('Acme')).toBeInTheDocument();
  expect(screen.queryByTestId('CakeIcon')).not.toBeInTheDocument();
  expect(screen.queryByTestId('BadgeIcon')).not.toBeInTheDocument();

  fireEvent.click(screen.getByRole('button', { name: /show all fields/i }));
  expect(screen.getByTestId('CakeIcon')).toBeInTheDocument();
  expect(screen.getByTestId('BadgeIcon')).toBeInTheDocument();

  fireEvent.click(screen.getByRole('button', { name: /hide empty fields/i }));
  expect(screen.queryByTestId('CakeIcon')).not.toBeInTheDocument();
});

test('without hideEmptyFields every enabled field shows and there is no toggle', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      enabledFields={resolveEnabledFields(['birthday', 'organization'])}
      contact={{ ID: 1, firstname: 'Jane' }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.getByTestId('CakeIcon')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /show all fields/i })).not.toBeInTheDocument();
});

test('a field being edited stays visible while collapsed', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      enabledFields={resolveEnabledFields(['birthday'])}
      hideEmptyFields
      editingField="birthday"
      contact={{ ID: 1, firstname: 'Jane' }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.getByTestId('CakeIcon')).toBeInTheDocument();
});

test('collapsing mid-edit keeps an open array-field editor and its draft', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      enabledFields={resolveEnabledFields(['emails', 'organization'])}
      hideEmptyFields
      contact={{ ID: 1, firstname: 'Jane', organization: 'Acme' }}
      onUpdateContact={vi.fn()}
    />
  );
  fireEvent.click(screen.getByRole('button', { name: /show all fields/i }));
  const emailRow = screen.getByTestId('EmailIcon').closest('.MuiBox-root')?.parentElement as HTMLElement;
  fireEvent.click(within(emailRow).getByLabelText('Edit'));
  expect(screen.getByRole('button', { name: 'Save' })).toBeInTheDocument();

  fireEvent.click(screen.getByRole('button', { name: /hide empty fields/i }));
  expect(screen.getByTestId('EmailIcon')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Save' })).toBeInTheDocument();
});

test('no empty-state message or toggle when the card has no fields to offer', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      enabledFields={resolveEnabledFields([])}
      hideEmptyFields
      contact={{ ID: 1, firstname: 'Jane' }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.queryByText(/no details filled in yet/i)).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /show all fields/i })).not.toBeInTheDocument();
});

test('shows the empty-state message when every offered field is empty', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      enabledFields={resolveEnabledFields(['birthday'])}
      hideEmptyFields
      contact={{ ID: 1, firstname: 'Jane' }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.getByText(/no details filled in yet/i)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: /show all fields/i })).toBeInTheDocument();
});

test('shows the vCard note when the field is enabled', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      enabledFields={resolveEnabledFields(['note'])}
      contact={{ firstname: 'Jane', note: 'Met at a wedding in Lisbon' }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.getByText('Note')).toBeInTheDocument();
  expect(screen.getByText('Met at a wedding in Lisbon')).toBeInTheDocument();
});

test('keeps the note hidden for a user who switched it off', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      enabledFields={resolveEnabledFields(['birthday'])}
      contact={{ firstname: 'Jane', note: 'Met at a wedding in Lisbon' }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.queryByText('Met at a wedding in Lisbon')).not.toBeInTheDocument();
});

function editDeceased(contact: object, onUpdateContact = vi.fn().mockResolvedValue(undefined)) {
  renderWithI18n(<ContactInformation {...baseProps} contact={{ firstname: 'Jane', ...contact }} onUpdateContact={onUpdateContact} />);
  const field = screen.getByTestId('HeartBrokenIcon').closest('.MuiBox-root') as HTMLElement;
  fireEvent.click(within(field).getByLabelText('Edit'));
  return onUpdateContact;
}

test('the date of death is typed into a text box with a placeholder, like every other date', async () => {
  const onUpdateContact = editDeceased({ is_deceased: true, deceased_date: '2020-01-15' });

  const input = screen.getByRole('textbox', { name: 'Date of death' }) as HTMLInputElement;
  expect(input.value).not.toBe(''); // the stored date, in the user's format
  expect(input.placeholder).not.toBe('');
  expect(screen.queryAllByRole('spinbutton')).toHaveLength(0);
  expect(screen.getByRole('button', { name: 'Choose date' })).toBeInTheDocument();

  fireEvent.click(screen.getByText('Save'));
  await waitFor(() => expect(onUpdateContact).toHaveBeenCalledWith({ is_deceased: true, deceased_date: '2020-01-15' }));
});

test('a date of death that cannot be read is not saved, and says so', async () => {
  const onUpdateContact = editDeceased({ is_deceased: true, deceased_date: '' });
  fireEvent.change(screen.getByRole('textbox', { name: 'Date of death' }), { target: { value: 'tomorrow' } });
  fireEvent.click(screen.getByText('Save'));
  expect(await screen.findByText(/Invalid date/)).toBeInTheDocument();
  expect(onUpdateContact).not.toHaveBeenCalled();

  // Cancelled and opened again, the editor starts clean.
  fireEvent.click(screen.getByText('Cancel'));
  const field = screen.getByTestId('HeartBrokenIcon').closest('.MuiBox-root') as HTMLElement;
  fireEvent.click(within(field).getByLabelText('Edit'));
  expect(screen.queryByText(/Invalid date/)).not.toBeInTheDocument();
});

test('an empty field shows the same dash, whatever its kind', () => {
  renderWithI18n(<ContactInformation {...baseProps} contact={{ firstname: 'Jane', is_deceased: false }} onUpdateContact={vi.fn()} />);
  expect(screen.getAllByText('—').length).toBeGreaterThanOrEqual(2); // birthday and deceased
  expect(screen.queryByText('-')).not.toBeInTheDocument();
});

test('a tab switched off in Settings is left out; the others stay', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      hiddenTabs={['employment_history']}
      contact={{ firstname: 'Jane' }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.queryByRole('tab', { name: 'Employment History' })).not.toBeInTheDocument();
  expect(screen.getByRole('tab', { name: 'Relationships' })).toBeInTheDocument();
});

test('an e-mail address and a phone number are links, and other text is not', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      enabledFields={resolveEnabledFields(['emails', 'phones', 'impps'])}
      contact={{
        firstname: 'Jane',
        emails: [{ type: 'home', value: 'jane@example.com' }],
        phones: [{ type: 'cell', value: '+49 (0)30 123456' }, { type: 'work', value: 'ask Tom' }],
        impps: [{ type: 'signal', value: '+49 30 999999' }],
      }}
      onUpdateContact={vi.fn()}
    />
  );

  expect(screen.getAllByRole('link').map((link) => [link.textContent, link.getAttribute('href')])).toEqual([
    ['jane@example.com', 'mailto:jane@example.com'],
    ['+49 (0)30 123456', 'tel:+4930123456'],
  ]);
  expect(screen.getByText(/ask Tom/)).toBeInTheDocument();
});

const socialProps = { ...baseProps, enabledFields: resolveEnabledFields(['social_profiles']) };


// A value that must never become a link. Put together here so that the linter
// does not take the test's own text for a script URL.
const scriptUrl = ['javascript', 'alert(1)'].join(':');

test('shows the social profiles, linking the web addresses', () => {
  renderWithI18n(
    <ContactInformation
      {...socialProps}
      contact={{
        firstname: 'Jane',
        social_profiles: [
          { type: 'linkedin', value: 'https://www.linkedin.com/in/example-person/' },
          { type: 'twitter', value: 'jane' },
          { type: '', value: scriptUrl },
        ],
      }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.getByText('Social profiles')).toBeInTheDocument();
  const link = screen.getByRole('link', { name: 'https://www.linkedin.com/in/example-person/' });
  expect(link).toHaveAttribute('href', 'https://www.linkedin.com/in/example-person/');
  expect(link).toHaveAttribute('rel', 'noopener noreferrer');
  expect(link.parentElement).toHaveTextContent('(LinkedIn)');
  expect(screen.getByText('jane (Twitter)')).toBeInTheDocument();
  expect(screen.getByText(scriptUrl)).toBeInTheDocument();
  expect(screen.getAllByRole('link')).toHaveLength(1);
});

test('editing the social profiles saves the rows that have a value', async () => {
  const onUpdateContact = vi.fn().mockResolvedValue(undefined);
  renderWithI18n(
    <ContactInformation
      {...socialProps}
      contact={{ firstname: 'Jane', social_profiles: [{ type: 'github', value: 'https://github.com/jane' }] }}
      onUpdateContact={onUpdateContact}
    />
  );
  fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
  fireEvent.change(screen.getByDisplayValue('https://github.com/jane'), { target: { value: 'https://github.com/jane-doe' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() =>
    expect(onUpdateContact).toHaveBeenCalledWith({ social_profiles: [{ type: 'github', value: 'https://github.com/jane-doe' }] })
  );
});

test('hides the social profiles when the field is switched off', () => {
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      contact={{ firstname: 'Jane', social_profiles: [{ type: 'github', value: 'https://github.com/jane' }] }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.queryByText('Social profiles')).not.toBeInTheDocument();
});

test('a phone shows its country, what was typed and what is wrong with it', () => {
  // A variable, not a literal in the prop: the contact type does not list the read-only phone parts.
  const phones = [
    { type: 'cell', value: '+33612345678', typed: '06 12 34 56 78', region: 'FR' },
    { type: 'cell', value: '112', typed: '112', issue: 'invalid' },
  ];
  renderWithI18n(
    <ContactInformation
      {...baseProps}
      enabledFields={resolveEnabledFields(['phones'])}
      contact={{ firstname: 'Jane', phones }}
      onUpdateContact={vi.fn()}
    />
  );
  expect(screen.getByText(/🇫🇷 France/)).toBeInTheDocument();
  expect(screen.getByText('typed as 06 12 34 56 78')).toBeInTheDocument();
  expect(screen.getByText('Not a valid phone number')).toBeInTheDocument();
  // Unchanged text is not repeated.
  expect(screen.queryByText('typed as 112')).not.toBeInTheDocument();
});
