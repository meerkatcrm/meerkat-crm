import { useState, useMemo } from 'react';
import { Card, CardContent, Divider, Link, Stack, Box, Tabs, Tab, Button, Typography, FormControlLabel, Switch } from '@mui/material';
import EmailIcon from '@mui/icons-material/Email';
import PhoneIcon from '@mui/icons-material/Phone';
import CakeIcon from '@mui/icons-material/Cake';
import HomeIcon from '@mui/icons-material/Home';
import WorkIcon from '@mui/icons-material/Work';
import BusinessIcon from '@mui/icons-material/Business';
import BadgeIcon from '@mui/icons-material/Badge';
import LanguageIcon from '@mui/icons-material/Language';
import ChatIcon from '@mui/icons-material/Chat';
import ShareIcon from '@mui/icons-material/Share';
import NotesIcon from '@mui/icons-material/Notes';
import InfoOutlinedIcon from '@mui/icons-material/InfoOutlined';
import ClearAllIcon from '@mui/icons-material/ClearAll';
import RestaurantIcon from '@mui/icons-material/Restaurant';
import PeopleIcon from '@mui/icons-material/People';
import AddIcon from '@mui/icons-material/Add';
import EditIcon from '@mui/icons-material/Edit';
import VisibilityOffIcon from '@mui/icons-material/VisibilityOff';
import { Checkbox } from '@mui/material';
import HeartBrokenIcon from '@mui/icons-material/HeartBroken';
import { useTranslation } from 'react-i18next';
import EditableField from './EditableField';
import DateField from './DateField';
import EditableArrayField from './EditableArrayField';
import MultiValueField from './MultiValueField';
import AddressFields from './AddressFields';
import RelationshipList from './RelationshipList';
import EmploymentHistoryList from './EmploymentHistoryList';
import GiftList from './GiftList';
import { Relationship, IncomingRelationship } from '../api/relationships';
import { EmploymentHistoryEntry } from '../api/employmentHistory';
import { Gift } from '../api/gifts';
import { Contact, ContactValue, ContactAddress } from '../api/contacts';
import { Reminder } from '../api/reminders';
import { ContactFieldKey, ContactTabKey, resolveEnabledFields } from '../contactFields';
import { useConfirm } from './ConfirmDialog';
import { useDateFormat, calculateAgeAtDate } from '../DateFormatProvider';
import { findBirthdayReminder } from '../utils/birthdayReminder';
import { mailtoHref, telHref, webHref, socialServiceName } from '../utils/contactLinks';
import { countryFlag, countryName } from '../utils/phoneCountry';

interface ContactInformationProps {
  contact: Partial<Contact>;
  editingField: string | null;
  editValue: string;
  validationError: string;
  onEditStart: (field: string, value: string) => void;
  onEditCancel: () => void;
  onEditSave: (field: string) => void;
  onEditValueChange: (value: string) => void;
  onUpdateContact: (partial: Partial<Contact>) => Promise<void>;
  enabledFields?: Set<ContactFieldKey>;
  // When true, empty fields stay hidden until the user expands them
  hideEmptyFields?: boolean;
  /** Optional tabs the user switched off in Settings (see OPTIONAL_CONTACT_TABS). */
  hiddenTabs?: string[];
  // Relationship props
  relationships?: Relationship[];
  incomingRelationships?: IncomingRelationship[];
  onAddRelationship?: () => void;
  onEditRelationship?: (relationship: Relationship) => void;
  onDeleteRelationship?: (relationshipId: number) => void;
  // Employment history props
  employmentHistory?: EmploymentHistoryEntry[];
  onAddEmploymentHistory?: () => void;
  onEditEmploymentHistory?: (entry: EmploymentHistoryEntry) => void;
  onDeleteEmploymentHistory?: (entryId: number) => void;
  onEndEmploymentHistory?: (entryId: number) => void;
  // Gift props
  gifts?: Gift[];
  onAddGift?: () => void;
  onEditGift?: (gift: Gift) => void;
  onDeleteGift?: (giftId: number) => void;
  onMarkGiftGiven?: (gift: Gift) => void;
  // Custom fields
  customFieldNames?: string[];
  // Birthday reminder
  reminders?: Reminder[];
  onToggleBirthdayReminder?: () => void;
  // Deletes the given reminders; offered for the open ones when the contact is marked deceased.
  onDeleteReminders?: (reminders: Reminder[]) => Promise<void>;
}

const iconSx = { mr: 1, color: 'text.secondary', fontSize: '1.2rem' };
const cloneValues = <T extends object>(v: T[]): T[] => v.map((x) => ({ ...x }));

export default function ContactInformation({
  contact,
  editingField,
  editValue,
  validationError,
  onEditStart,
  onEditCancel,
  onEditSave,
  onEditValueChange,
  onUpdateContact,
  enabledFields,
  hideEmptyFields = false,
  hiddenTabs = [],
  relationships = [],
  incomingRelationships = [],
  onAddRelationship,
  onEditRelationship,
  onDeleteRelationship,
  employmentHistory = [],
  onAddEmploymentHistory,
  onEditEmploymentHistory,
  onDeleteEmploymentHistory,
  onEndEmploymentHistory,
  gifts = [],
  onAddGift,
  onEditGift,
  onDeleteGift,
  onMarkGiftGiven,
  customFieldNames = [],
  reminders = [],
  onToggleBirthdayReminder,
  onDeleteReminders,
}: ContactInformationProps) {
  const { t, i18n } = useTranslation();
  const { confirm, confirmDialog } = useConfirm();
  const { formatBirthday, formatDate, parseDateInput, getBirthdayPlaceholder, calculateAge } = useDateFormat();
  const [deceasedDateError, setDeceasedDateError] = useState('');
  const [activeTab, setActiveTab] = useState<'general' | 'relationships' | ContactTabKey>('general');
  const tabShown = (key: ContactTabKey) => !hiddenTabs.includes(key);
  const enabled = enabledFields ?? resolveEnabledFields(null);
  const isOn = (key: ContactFieldKey) => enabled.has(key);

  // Expanded state is per contact; the parent remounts this component (key) on navigation.
  const [showAllFields, setShowAllFields] = useState(false);
  const collapsed = hideEmptyFields && !showAllFields;

  // Array fields keep their editor state internally, so track which are open to keep them
  // mounted (and their draft alive) when the user collapses mid-edit.
  const [arrayEditing, setArrayEditing] = useState<Set<ContactFieldKey>>(() => new Set());
  const trackEditing = (key: ContactFieldKey) => (isEditing: boolean) =>
    setArrayEditing((prev) => {
      const next = new Set(prev);
      if (isEditing) next.add(key);
      else next.delete(key);
      return next;
    });

  const isFilled = (key: ContactFieldKey): boolean => {
    switch (key) {
      case 'emails':
      case 'phones':
      case 'addresses':
      case 'urls':
      case 'impps':
      case 'social_profiles':
        return (contact[key]?.length ?? 0) > 0;
      case 'is_deceased':
        return !!contact.is_deceased;
      default: {
        const value = contact[key];
        return typeof value === 'string' && value.trim() !== '';
      }
    }
  };
  const isCustomFilled = (name: string) => (contact.custom_fields?.[name] ?? '').trim() !== '';

  // show()/showCustom() tally what the card offers and what it renders, so the toggle and the
  // empty-state message follow the JSX below without a second hand-kept list of fields.
  const tally = { available: 0, shown: 0 };
  const countShown = (visible: boolean) => {
    tally.available++;
    if (visible) tally.shown++;
    return visible;
  };
  // A field being edited stays visible even if it is (or becomes) empty.
  const show = (key: ContactFieldKey) =>
    isOn(key) &&
    countShown(!collapsed || isFilled(key) || editingField === key || arrayEditing.has(key));
  const showCustom = (name: string) =>
    countShown(!collapsed || isCustomFilled(name) || editingField === `custom_field_${name}`);

  const hasBirthdayReminder = useMemo(
    () => !!(contact.birthday && findBirthdayReminder(reminders, contact.birthday)),
    [reminders, contact.birthday]
  );

  const birthdayAgeSuffix = useMemo(() => {
    if (!contact.birthday) return undefined;
    // Someone who has died has the age they reached, or none when the date is not known.
    const age = !contact.is_deceased
      ? calculateAge(contact.birthday)
      : contact.deceased_date ? calculateAgeAtDate(contact.birthday, contact.deceased_date) : null;
    if (age === null) return undefined;
    return t('dashboard.yearsOld', { age });
  }, [contact.birthday, contact.is_deceased, contact.deceased_date, t, calculateAge]);

  // A profile with a web address opens in a new tab; the service is named as it writes itself.
  const renderSocialProfiles = (rows: ContactValue[] | undefined) => {
    if (!rows || rows.length === 0) return (
      <Typography variant="body2" sx={{ color: 'text.disabled' }}>—</Typography>
    );
    return (
      <Stack>
        {rows.map((profile, i) => {
          const href = webHref(profile.value);
          return (
            <Typography key={i} variant="body2">
              {href ? (
                <Link href={href} target="_blank" rel="noopener noreferrer" underline="hover" sx={{ display: 'inline-block', py: 0.25 }}>
                  {profile.value}
                </Link>
              ) : profile.value}
              {profile.type ? ` (${socialServiceName(profile.type)})` : ''}
            </Typography>
          );
        })}
      </Stack>
    );
  };

  // With hrefOf, each value it gives a link for can be tapped (to call, to write an e-mail).
  const renderValueList = (rows: (ContactValue & { typed?: string; region?: string; issue?: string })[] | undefined, hrefOf?: (value: string) => string | undefined) => {
    if (!rows || rows.length === 0) return (
      <Typography variant="body2" sx={{
        color: "text.disabled"
      }}>—</Typography>
    );
    return (
      <Stack>
        {rows.map((r, i) => {
          const href = hrefOf?.(r.value);
          return (
            <Typography key={i} variant="body2">
              {href ? (
                // The padding gives a finger a target of 24px, the least WCAG asks for.
                <Link href={href} underline="hover" sx={{ display: 'inline-block', py: 0.25 }}>{r.value}</Link>
              ) : r.value}
              {r.type ? ` (${t(`contacts.types.${r.type}`, r.type)})` : ''}
              {r.region ? ` · ${countryFlag(r.region)} ${countryName(r.region, i18n.language)}` : ''}
              {r.typed && r.typed !== r.value ? (
                <Typography component="span" variant="caption" sx={{ display: 'block', color: 'text.secondary' }}>
                  {t('contacts.typedAs', { typed: r.typed })}
                </Typography>
              ) : null}
              {r.issue ? (
                <Typography component="span" variant="caption" sx={{ display: 'block', color: 'warning.main' }}>
                  {t(`contacts.phoneIssue.${r.issue}`)}
                </Typography>
              ) : null}
            </Typography>
          );
        })}
      </Stack>
    );
  };

  const renderAddressList = (rows: ContactAddress[] | undefined) => {
    if (!rows || rows.length === 0) return (
      <Typography variant="body2" sx={{
        color: "text.disabled"
      }}>—</Typography>
    );
    return (
      <Stack spacing={0.5}>
        {rows.map((a, i) => (
          <Typography key={i} variant="body2">
            {[a.street, a.city, a.region, a.postal, a.country].filter(Boolean).join(', ')}
            {a.type ? ` (${t(`contacts.types.${a.type}`, a.type)})` : ''}
          </Typography>
        ))}
      </Stack>
    );
  };

  // Built before the toggle below so the show() tally is complete when the toggle reads it.
  const generalFields = (
    <Stack spacing={2}>
      {show('emails') && (
        <EditableArrayField<ContactValue[]>
          onEditingChange={trackEditing('emails')}
          icon={<EmailIcon sx={iconSx} />}
          label={t('contactDetail.email')}
          value={contact.emails || []}
          cloneValue={cloneValues}
          renderDisplay={(rows) => renderValueList(rows, mailtoHref)}
          renderEditor={(draft, setDraft) => (
            <MultiValueField label={t('contacts.email')} value={draft} onChange={setDraft} valueType="email" defaultType="home" />
          )}
          onSave={(draft) => {
            const clean = draft.filter((e) => e.value.trim());
            return onUpdateContact({ emails: clean, email: clean[0]?.value || '' });
          }}
        />
      )}

      {show('phones') && (
        <EditableArrayField<ContactValue[]>
          onEditingChange={trackEditing('phones')}
          icon={<PhoneIcon sx={iconSx} />}
          label={t('contactDetail.phone')}
          value={contact.phones || []}
          cloneValue={cloneValues}
          renderDisplay={(rows) => renderValueList(rows, telHref)}
          renderEditor={(draft, setDraft) => (
            <MultiValueField label={t('contacts.phone')} value={draft} onChange={setDraft} valueType="tel" defaultType="cell" />
          )}
          onSave={(draft) => {
            const clean = draft.filter((p) => p.value.trim());
            return onUpdateContact({ phones: clean, phone: clean[0]?.value || '' });
          }}
        />
      )}

      {show('addresses') && (
        <EditableArrayField<ContactAddress[]>
          onEditingChange={trackEditing('addresses')}
          icon={<HomeIcon sx={iconSx} />}
          label={t('contactDetail.address')}
          value={contact.addresses || []}
          cloneValue={cloneValues}
          renderDisplay={renderAddressList}
          renderEditor={(draft, setDraft) => (
            <AddressFields label={t('contacts.address')} value={draft} onChange={setDraft} />
          )}
          onSave={(draft) => {
            const clean = draft.filter(
              (a) => a.street.trim() || a.city.trim() || a.region.trim() || a.postal.trim() || a.country.trim()
            );
            return onUpdateContact({ addresses: clean, address: clean.length === 0 ? '' : undefined });
          }}
        />
      )}

      {show('urls') && (
        <EditableArrayField<ContactValue[]>
          onEditingChange={trackEditing('urls')}
          icon={<LanguageIcon sx={iconSx} />}
          label={t('contacts.urls')}
          value={contact.urls || []}
          cloneValue={cloneValues}
          renderDisplay={renderValueList}
          renderEditor={(draft, setDraft) => (
            <MultiValueField label={t('contacts.urls')} value={draft} onChange={setDraft} valueType="url" defaultType="home" />
          )}
          onSave={(draft) => onUpdateContact({ urls: draft.filter((u) => u.value.trim()) })}
        />
      )}

      {show('impps') && (
        <EditableArrayField<ContactValue[]>
          onEditingChange={trackEditing('impps')}
          icon={<ChatIcon sx={iconSx} />}
          label={t('contacts.impps')}
          value={contact.impps || []}
          cloneValue={cloneValues}
          renderDisplay={renderValueList}
          renderEditor={(draft, setDraft) => (
            <MultiValueField label={t('contacts.impps')} value={draft} onChange={setDraft} defaultType="" freeTextType />
          )}
          onSave={(draft) => onUpdateContact({ impps: draft.filter((i) => i.value.trim()) })}
        />
      )}

      {show('social_profiles') && (
        <EditableArrayField<ContactValue[]>
          onEditingChange={trackEditing('social_profiles')}
          icon={<ShareIcon sx={iconSx} />}
          label={t('contacts.socialProfiles')}
          value={contact.social_profiles || []}
          cloneValue={cloneValues}
          renderDisplay={renderSocialProfiles}
          renderEditor={(draft, setDraft) => (
            <MultiValueField label={t('contacts.socialProfiles')} value={draft} onChange={setDraft} defaultType="" freeTextType />
          )}
          onSave={(draft) => onUpdateContact({ social_profiles: draft.filter((p) => p.value.trim()) })}
        />
      )}

      {show('birthday') && (
        <>
          <EditableField
            icon={<CakeIcon sx={iconSx} />}
            label={t('contactDetail.birthday')}
            field="birthday"
            value={contact.birthday || ''}
            formattedDisplayValue={contact.birthday ? formatBirthday(contact.birthday) : undefined}
            placeholder={getBirthdayPlaceholder()}
            displaySuffix={birthdayAgeSuffix}
            isEditing={editingField === 'birthday'}
            editValue={editValue}
            validationError={validationError}
            onEditStart={onEditStart}
            onEditCancel={onEditCancel}
            onEditSave={onEditSave}
            onEditValueChange={onEditValueChange}
          />
          {contact.birthday && onToggleBirthdayReminder && (
            <FormControlLabel
              sx={{ ml: 4 }}
              control={
                <Switch
                  checked={hasBirthdayReminder}
                  onChange={onToggleBirthdayReminder}
                />
              }
              label={t('contactDetail.birthdayReminder')}
            />
          )}
        </>
      )}

      {show('is_deceased') && (
        <EditableArrayField<{ isDeceased: boolean; deceasedDate: string }>
          onEditingChange={(isEditing) => {
            // A refused date belongs to the edit it was typed in.
            setDeceasedDateError('');
            trackEditing('is_deceased')(isEditing);
          }}
          icon={<HeartBrokenIcon sx={iconSx} />}
          label={t('contactDetail.deceased')}
          value={{
            isDeceased: contact.is_deceased ?? false,
            // As typed, in the user's date format: the editor is a text box like every other date's.
            deceasedDate: contact.deceased_date ? formatDate(contact.deceased_date) : '',
          }}
          cloneValue={(v) => ({ ...v })}
          renderDisplay={(v) => {
            if (!v.isDeceased) {
              return (
                <Typography variant="body2" sx={{
                  color: "text.disabled"
                }}>—</Typography>
              );
            }
            const age = contact.deceased_date && contact.birthday
              ? calculateAgeAtDate(contact.birthday, contact.deceased_date)
              : null;
            return (
              <Typography variant="body2">
                {contact.deceased_date ? formatBirthday(contact.deceased_date) : t('contactDetail.deceasedYes')}
                {age !== null && ` ${t('dashboard.yearsOld', { age })}`}
              </Typography>
            );
          }}
          renderEditor={(draft, setDraft) => (
            <Box>
              <FormControlLabel
                control={
                  <Checkbox
                    checked={draft.isDeceased}
                    onChange={(e) =>
                      setDraft({
                        isDeceased: e.target.checked,
                        deceasedDate: e.target.checked ? draft.deceasedDate : '',
                      })
                    }
                  />
                }
                label={t('contactDetail.deceased')}
              />
              {draft.isDeceased && (
                <DateField
                  label={t('contactDetail.deceasedDate')}
                  value={draft.deceasedDate}
                  onChange={(deceasedDate) => {
                    setDraft({ ...draft, deceasedDate });
                    setDeceasedDateError('');
                  }}
                  error={!!deceasedDateError}
                  helperText={deceasedDateError || undefined}
                  size="small"
                  fullWidth
                  sx={{ mt: 1 }}
                />
              )}
            </Box>
          )}
          onSave={async (draft) => {
            const typed = draft.isDeceased ? draft.deceasedDate.trim() : '';
            const deceasedDate = typed ? parseDateInput(typed) : '';
            if (deceasedDate === null) {
              // Not a date: stay in the editor. The server judges the rest (past, after the birthday).
              setDeceasedDateError(t('validation.deceasedDate'));
              throw new Error('invalid date of death');
            }
            setDeceasedDateError('');
            await onUpdateContact({
              is_deceased: draft.isDeceased,
              deceased_date: deceasedDate,
            });
            // Reminders to call or visit would stay due, and keep going out by mail.
            const newlyDeceased = draft.isDeceased && !contact.is_deceased;
            const open = reminders.filter((reminder) => !reminder.completed);
            if (newlyDeceased && open.length > 0 && onDeleteReminders && await confirm({
              message: t('contactDetail.deceasedDeleteReminders', { count: open.length }),
              confirmLabel: t('common.delete'),
              cancelLabel: t('contactDetail.deceasedKeepReminders'),
              destructive: true,
            })) {
              await onDeleteReminders(open);
            }
          }}
        />
      )}

      {show('organization') && (
        <EditableField
          icon={<BusinessIcon sx={iconSx} />}
          label={t('contacts.organization')}
          field="organization"
          value={contact.organization || ''}
          isEditing={false}
          readOnly
          editValue={editValue}
          validationError={validationError}
          onEditStart={onEditStart}
          onEditCancel={onEditCancel}
          onEditSave={onEditSave}
          onEditValueChange={onEditValueChange}
        />
      )}

      {show('department') && (
        <EditableField
          icon={<BusinessIcon sx={iconSx} />}
          label={t('contacts.department')}
          field="department"
          value={contact.department || ''}
          isEditing={false}
          readOnly
          editValue={editValue}
          validationError={validationError}
          onEditStart={onEditStart}
          onEditCancel={onEditCancel}
          onEditSave={onEditSave}
          onEditValueChange={onEditValueChange}
        />
      )}

      {show('job_title') && (
        <EditableField
          icon={<BadgeIcon sx={iconSx} />}
          label={t('contacts.jobTitle')}
          field="job_title"
          value={contact.job_title || ''}
          isEditing={false}
          readOnly
          editValue={editValue}
          validationError={validationError}
          onEditStart={onEditStart}
          onEditCancel={onEditCancel}
          onEditSave={onEditSave}
          onEditValueChange={onEditValueChange}
        />
      )}

      {show('role') && (
        <EditableField
          icon={<BadgeIcon sx={iconSx} />}
          label={t('contacts.role')}
          field="role"
          value={contact.role || ''}
          isEditing={false}
          readOnly
          editValue={editValue}
          validationError={validationError}
          onEditStart={onEditStart}
          onEditCancel={onEditCancel}
          onEditSave={onEditSave}
          onEditValueChange={onEditValueChange}
        />
      )}

      {show('work_information') && (
        <EditableField
          icon={<WorkIcon sx={{ ...iconSx, mt: 0.5 }} />}
          label={t('contactDetail.workInfo')}
          field="work_information"
          value={contact.work_information || ''}
          multiline
          isEditing={editingField === 'work_information'}
          editValue={editValue}
          validationError={validationError}
          onEditStart={onEditStart}
          onEditCancel={onEditCancel}
          onEditSave={onEditSave}
          onEditValueChange={onEditValueChange}
        />
      )}

      {show('food_preference') && (
        <EditableField
          icon={<RestaurantIcon sx={{ ...iconSx, mt: 0.5 }} />}
          label={t('contactDetail.foodPreferences')}
          field="food_preference"
          value={contact.food_preference || ''}
          multiline
          isEditing={editingField === 'food_preference'}
          editValue={editValue}
          validationError={validationError}
          onEditStart={onEditStart}
          onEditCancel={onEditCancel}
          onEditSave={onEditSave}
          onEditValueChange={onEditValueChange}
        />
      )}

      {show('how_we_met') && (
        <EditableField
          icon={<PeopleIcon sx={{ ...iconSx, mt: 0.5 }} />}
          label={t('contactDetail.howWeMet')}
          field="how_we_met"
          value={contact.how_we_met || ''}
          multiline
          isEditing={editingField === 'how_we_met'}
          editValue={editValue}
          validationError={validationError}
          onEditStart={onEditStart}
          onEditCancel={onEditCancel}
          onEditSave={onEditSave}
          onEditValueChange={onEditValueChange}
        />
      )}

      {show('contact_information') && (
        <EditableField
          icon={<NotesIcon sx={{ ...iconSx, mt: 0.5 }} />}
          label={t('contactDetail.additionalInfo')}
          field="contact_information"
          value={contact.contact_information || ''}
          multiline
          isEditing={editingField === 'contact_information'}
          editValue={editValue}
          validationError={validationError}
          onEditStart={onEditStart}
          onEditCancel={onEditCancel}
          onEditSave={onEditSave}
          onEditValueChange={onEditValueChange}
        />
      )}

      {show('note') && (
        <EditableField
          icon={<InfoOutlinedIcon sx={{ ...iconSx, mt: 0.5 }} />}
          label={t('contacts.note')}
          field="note"
          value={contact.note || ''}
          multiline
          isEditing={editingField === 'note'}
          editValue={editValue}
          validationError={validationError}
          onEditStart={onEditStart}
          onEditCancel={onEditCancel}
          onEditSave={onEditSave}
          onEditValueChange={onEditValueChange}
        />
      )}

      {/* Custom Fields */}
      {customFieldNames.filter(showCustom).map((fieldName) => (
        <EditableField
          key={`custom_field_${fieldName}`}
          icon={<ClearAllIcon sx={{ ...iconSx, mt: 0.5 }} />}
          label={fieldName}
          field={`custom_field_${fieldName}`}
          value={contact.custom_fields?.[fieldName] || ''}
          multiline
          isEditing={editingField === `custom_field_${fieldName}`}
          editValue={editValue}
          validationError={validationError}
          onEditStart={onEditStart}
          onEditCancel={onEditCancel}
          onEditSave={onEditSave}
          onEditValueChange={onEditValueChange}
        />
      ))}
    </Stack>
  );
  const hasHiddenFields = tally.available > tally.shown;
  const nothingShown = tally.available > 0 && tally.shown === 0;

  return (
    <Card sx={{ flex: 1, minWidth: 0 }}>
      {confirmDialog}
      <Box sx={{ borderBottom: 1, borderColor: 'divider' }}>
        <Tabs
          value={activeTab}
          onChange={(_, newValue) => setActiveTab(newValue)}
          aria-label="contact information tabs"
          variant="scrollable"
          scrollButtons="auto"
          allowScrollButtonsMobile
        >
          <Tab value="general" label={t('contactDetail.generalInfo')} />
          <Tab value="relationships" label={t('relationships.title')} />
          {tabShown('employment_history') && <Tab value="employment_history" label={t('employmentHistory.title')} />}
          {tabShown('gifts') && <Tab value="gifts" label={t('gifts.title')} />}
        </Tabs>
      </Box>

      {/* General Information Tab */}
      {activeTab === 'general' && (
        <CardContent sx={{ py: 2 }}>
          {hideEmptyFields && (showAllFields || hasHiddenFields) && (
            <Box sx={{ display: 'flex', justifyContent: 'flex-end', mb: 1.5 }}>
              <Button
                startIcon={showAllFields ? <VisibilityOffIcon /> : <EditIcon />}
                onClick={() => setShowAllFields(!showAllFields)}
                variant="outlined"
                size="small"
              >
                {showAllFields ? t('contactDetail.hideEmptyFields') : t('contactDetail.showAllFields')}
              </Button>
            </Box>
          )}
          {nothingShown && (
            <Typography variant="body2" sx={{
              color: "text.secondary"
            }}>
              {t('contactDetail.noFilledFields')}
            </Typography>
          )}
          {generalFields}
        </CardContent>
      )}

      {/* Relationships Tab */}
      {activeTab === 'relationships' && (
        <CardContent sx={{ py: 2 }}>
          <Box sx={{ display: 'flex', justifyContent: 'flex-end', mb: 1.5 }}>
            <Button
              startIcon={<AddIcon />}
              onClick={onAddRelationship}
              variant="outlined"
              size="small"
            >
              {t('relationships.addRelationship')}
            </Button>
          </Box>
          <Divider sx={{ mb: 1.5 }} />
          <RelationshipList
            relationships={relationships}
            incomingRelationships={incomingRelationships}
            onEdit={onEditRelationship || (() => {})}
            onDelete={onDeleteRelationship || (() => {})}
          />
        </CardContent>
      )}

      {/* Employment History Tab */}
      {activeTab === 'employment_history' && tabShown('employment_history') && (
        <CardContent sx={{ py: 2 }}>
          <Box sx={{ display: 'flex', justifyContent: 'flex-end', mb: 1.5 }}>
            <Button
              startIcon={<AddIcon />}
              onClick={onAddEmploymentHistory}
              variant="outlined"
              size="small"
            >
              {t('employmentHistory.addEntry')}
            </Button>
          </Box>
          <Divider sx={{ mb: 1.5 }} />
          <EmploymentHistoryList
            entries={employmentHistory}
            onEdit={onEditEmploymentHistory || (() => {})}
            onDelete={onDeleteEmploymentHistory || (() => {})}
            onEnd={onEndEmploymentHistory || (() => {})}
          />
        </CardContent>
      )}

      {/* Gifts Tab */}
      {activeTab === 'gifts' && tabShown('gifts') && (
        <CardContent sx={{ py: 2 }}>
          <Box sx={{ display: 'flex', justifyContent: 'flex-end', mb: 1.5 }}>
            <Button startIcon={<AddIcon />} onClick={onAddGift} variant="outlined" size="small">
              {t('gifts.addGift')}
            </Button>
          </Box>
          <Divider sx={{ mb: 1.5 }} />
          <GiftList
            gifts={gifts}
            contactId={contact.ID ?? 0}
            onEdit={onEditGift || (() => {})}
            onDelete={onDeleteGift || (() => {})}
            onMarkGiven={onMarkGiftGiven || (() => {})}
          />
        </CardContent>
      )}
    </Card>
  );
}
