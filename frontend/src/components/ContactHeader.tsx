import { Box, Card, CardContent, Avatar, Typography, Chip, IconButton, Stack, TextField, Autocomplete, Button, Tooltip } from '@mui/material';
import EditIcon from '@mui/icons-material/Edit';
import SaveIcon from '@mui/icons-material/Save';
import CloseIcon from '@mui/icons-material/Close';
import DeleteIcon from '@mui/icons-material/Delete';
import AddIcon from '@mui/icons-material/Add';
import CameraAltIcon from '@mui/icons-material/CameraAlt';
import AutoModeIcon from '@mui/icons-material/AutoMode';
import ArchiveIcon from '@mui/icons-material/Archive';
import UnarchiveIcon from '@mui/icons-material/Unarchive';
import ContactMailIcon from '@mui/icons-material/ContactMail';
import CallMergeIcon from '@mui/icons-material/CallMerge';
import PhotoLibraryIcon from '@mui/icons-material/PhotoLibrary';
import AccountCircleIcon from '@mui/icons-material/AccountCircle';
import { useTranslation } from 'react-i18next';
import { ContactFieldKey, resolveEnabledFields } from '../contactFields';
import { contactDisplayName, contactInitial } from '../utils/contactName';
import GenderField, { genderLabel } from './GenderField';

export interface ProfileValues {
  prefix: string;
  firstname: string;
  middle_name: string;
  lastname: string;
  suffix: string;
  nickname: string;
  gender: string;
  pronouns: string;
}

interface ContactHeaderProps {
  contact: {
    ID: number;
    prefix?: string;
    firstname: string;
    middle_name?: string;
    lastname: string;
    suffix?: string;
    nickname?: string;
    gender?: string;
    pronouns?: string;
    circles?: string[];
    archived?: boolean;
  };
  profilePic: string;
  editingProfile: boolean;
  profileValues: ProfileValues;
  enabledFields?: Set<ContactFieldKey>;
  editingCircles: boolean;
  newCircleName: string;
  availableCircles: string[];
  onStartEditProfile: () => void;
  onCancelEditProfile: () => void;
  onSaveProfile: () => void;
  onDeleteContact: () => void;
  onProfileValueChange: (values: ProfileValues) => void;
  onToggleEditCircles: () => void;
  onAddCircle: (circleName?: string) => void;
  onDeleteCircle: (circle: string) => void;
  onNewCircleNameChange: (name: string) => void;
  /** Omitted when photo uploads are unavailable (demo mode): the avatar is then not clickable. */
  onUploadProfilePicture?: () => void;
  onStayInTouch?: () => void;
  onArchiveContact?: () => void;
  onUnarchiveContact?: () => void;
  onExportVcard?: () => void;
  onMergeContact?: () => void;
  /** Opens the contact's Immich person. Omitted when the user has no Immich connection. */
  onImmich?: () => void;
  /** True when this contact is marked as the user themself ("me"); the mark is set in Settings. */
  isSelf?: boolean;
}

export default function ContactHeader({
  contact,
  profilePic,
  editingProfile,
  profileValues,
  enabledFields,
  editingCircles,
  newCircleName,
  availableCircles,
  onStartEditProfile,
  onCancelEditProfile,
  onSaveProfile,
  onDeleteContact,
  onProfileValueChange,
  onToggleEditCircles,
  onAddCircle,
  onDeleteCircle,
  onNewCircleNameChange,
  onUploadProfilePicture,
  onStayInTouch,
  onArchiveContact,
  onUnarchiveContact,
  onExportVcard,
  onMergeContact,
  onImmich,
  isSelf = false
}: ContactHeaderProps) {
  const { t } = useTranslation();
  const enabled = enabledFields ?? resolveEnabledFields(null);
  const isOn = (key: ContactFieldKey) => enabled.has(key);

  const displayName = contactDisplayName(contact, { nickname: true, full: true });

  return (
    <Card sx={{ mb: 1.5 }}>
      <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
        <Box sx={{ display: 'flex', flexDirection: { xs: 'column', sm: 'row' }, alignItems: 'flex-start', gap: 1.5 }}>
          <Box
            sx={{
              position: 'relative',
              '&:hover .camera-badge': {
                opacity: 1
              }
            }}
          >
            <Avatar
              src={profilePic || undefined}
              alt={displayName}
              sx={{
                width: 90,
                height: 90,
                cursor: onUploadProfilePicture ? 'pointer' : 'default',
                bgcolor: 'primary.main',
                fontSize: '2rem',
                '&:hover': onUploadProfilePicture ? { opacity: 0.8 } : undefined
              }}
              onClick={onUploadProfilePicture}
            >
              {contactInitial(contact)}
            </Avatar>
            {onUploadProfilePicture && (
              <IconButton
                className="camera-badge"
                size="small"
                aria-label={t('profilePicture.title')}
                onClick={onUploadProfilePicture}
                sx={{
                  position: 'absolute',
                  bottom: -4,
                  right: -4,
                  bgcolor: 'primary.main',
                  color: 'white',
                  width: 22,
                  height: 22,
                  opacity: 0,
                  transition: 'opacity 0.2s',
                  '&:hover': { bgcolor: 'primary.dark' }
                }}
              >
                <CameraAltIcon sx={{ fontSize: 14 }} />
              </IconButton>
            )}
          </Box>
          <Box sx={{ flex: 1, minWidth: 0, width: { xs: '100%', sm: 'auto' } }}>
            {editingProfile ? (
              // Edit Mode
              <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                {isOn('prefix') && (
                  <TextField
                    label={t('contacts.prefix')}
                    value={profileValues.prefix}
                    onChange={(e) => onProfileValueChange({ ...profileValues, prefix: e.target.value })}
                    size="small"
                  />
                )}
                <TextField
                  label={t('contactDetail.firstname')}
                  value={profileValues.firstname}
                  onChange={(e) => onProfileValueChange({ ...profileValues, firstname: e.target.value })}
                  size="small"
                  required
                  autoFocus
                />
                {isOn('middle_name') && (
                  <TextField
                    label={t('contacts.middleName')}
                    value={profileValues.middle_name}
                    onChange={(e) => onProfileValueChange({ ...profileValues, middle_name: e.target.value })}
                    size="small"
                  />
                )}
                <TextField
                  label={t('contactDetail.lastname')}
                  value={profileValues.lastname}
                  onChange={(e) => onProfileValueChange({ ...profileValues, lastname: e.target.value })}
                  size="small"
                />
                {isOn('suffix') && (
                  <TextField
                    label={t('contacts.suffix')}
                    value={profileValues.suffix}
                    onChange={(e) => onProfileValueChange({ ...profileValues, suffix: e.target.value })}
                    size="small"
                  />
                )}
                <TextField
                  label={t('contactDetail.nickname')}
                  value={profileValues.nickname}
                  onChange={(e) => onProfileValueChange({ ...profileValues, nickname: e.target.value })}
                  size="small"
                />
                <GenderField
                  label={t('contactDetail.gender')}
                  value={profileValues.gender}
                  onChange={(gender) => onProfileValueChange({ ...profileValues, gender })}
                  size="small"
                />
                <TextField
                  label={t('contacts.pronouns')}
                  value={profileValues.pronouns}
                  onChange={(e) => onProfileValueChange({ ...profileValues, pronouns: e.target.value })}
                  size="small"
                  slotProps={{ htmlInput: { maxLength: 50 } }}
                />
                <Box sx={{ display: 'flex', gap: 1, justifyContent: 'space-between' }}>
                  <IconButton
                    size="small"
                    color="error"
                    onClick={onDeleteContact}
                    title={t('contactDetail.deleteContact')}
                  >
                    <DeleteIcon />
                  </IconButton>
                  <Box sx={{ display: 'flex', gap: 1 }}>
                    <IconButton size="small" color="primary" onClick={onSaveProfile} aria-label={t('common.save')}>
                      <SaveIcon />
                    </IconButton>
                    <IconButton size="small" onClick={onCancelEditProfile} aria-label={t('common.cancel')}>
                      <CloseIcon />
                    </IconButton>
                  </Box>
                </Box>
              </Box>
            ) : (
              // View Mode
              <>
                {(isSelf || contact.archived) && (
                  <Stack direction="row" spacing={1} sx={{ mb: 1 }}>
                    {isSelf && (
                      <Chip
                        icon={<AccountCircleIcon />}
                        label={t('contactDetail.self.badge')}
                        color="primary"
                        size="small"
                      />
                    )}
                    {contact.archived && (
                      <Chip
                        label={t('contactDetail.archivedBadge')}
                        color="warning"
                        size="small"
                      />
                    )}
                  </Stack>
                )}
                <Box
                  sx={{
                    display: 'flex',
                    alignItems: 'flex-start',
                    justifyContent: 'space-between',
                    flexWrap: 'wrap',
                    gap: 0.5,
                    '&:hover .edit-icon': {
                      opacity: 1
                    }
                  }}
                >
                  <Box sx={{ display: 'flex', alignItems: 'center', minWidth: 0 }}>
                    <Typography variant="h5" sx={{ fontWeight: 500, lineHeight: 1.2, overflowWrap: 'anywhere' }}>
                      {displayName}
                    </Typography>
                    <IconButton
                      className="edit-icon"
                      size="small"
                      onClick={onStartEditProfile}
                      sx={{
                        ml: 1,
                        opacity: 0,
                        transition: 'opacity 0.2s'
                      }}
                    >
                      <EditIcon fontSize="small" />
                    </IconButton>
                  </Box>
                  <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, alignItems: 'center' }}>
                    {onExportVcard && (
                      <Tooltip title={t('contactDetail.exportVcard')}>
                        <IconButton size="small" onClick={() => onExportVcard()}>
                          <ContactMailIcon fontSize="small" />
                        </IconButton>
                      </Tooltip>
                    )}
                    {onMergeContact && (
                      <Tooltip title={t('contacts.merge.withAnother')}>
                        <IconButton size="small" onClick={() => onMergeContact()} aria-label={t('contacts.merge.withAnother')}>
                          <CallMergeIcon fontSize="small" />
                        </IconButton>
                      </Tooltip>
                    )}
                    {onImmich && (
                      <Tooltip title={t('immich.person.title')}>
                        <IconButton size="small" onClick={() => onImmich()} aria-label={t('immich.person.title')}>
                          <PhotoLibraryIcon fontSize="small" />
                        </IconButton>
                      </Tooltip>
                    )}
                    {contact.archived ? (
                      onUnarchiveContact && (
                        <Button
                          variant="outlined"
                          size="small"
                          color="success"
                          startIcon={<UnarchiveIcon />}
                          onClick={onUnarchiveContact}
                        >
                          {t('contactDetail.unarchive')}
                        </Button>
                      )
                    ) : (
                      <>
                        {onStayInTouch && (
                          <Button
                            variant="outlined"
                            size="small"
                            startIcon={<AutoModeIcon />}
                            onClick={onStayInTouch}
                          >
                            {t('contactDetail.stayInTouch')}
                          </Button>
                        )}
                        {onArchiveContact && (
                          <Button
                            variant="outlined"
                            size="small"
                            color="warning"
                            startIcon={<ArchiveIcon />}
                            onClick={onArchiveContact}
                          >
                            {t('contactDetail.archive')}
                          </Button>
                        )}
                      </>
                    )}
                  </Box>
                </Box>
                {(contact.gender || contact.pronouns) && (
                  <Typography
                    variant="body2"
                    sx={{
                      color: "text.secondary",
                      mt: 0.25
                    }}>
                    {[contact.gender && genderLabel(t, contact.gender), contact.pronouns].filter(Boolean).join(' · ')}
                  </Typography>
                )}
              </>
            )}

            {/* Circles Section */}
            <Box
              sx={{
                mt: 1,
                '&:hover .edit-icon': {
                  opacity: 1
                }
              }}
            >
              <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, mb: 0.5 }}>
                <Typography variant="caption" sx={{
                  color: "text.secondary"
                }}>
                  {t('contactDetail.circles')}
                </Typography>
                <IconButton
                  className="edit-icon"
                  size="small"
                  onClick={onToggleEditCircles}
                  sx={{
                    ml: 'auto',
                    opacity: 0,
                    transition: 'opacity 0.2s'
                  }}
                >
                  <EditIcon fontSize="small" />
                </IconButton>
              </Box>

              {editingCircles ? (
                // Edit Mode
                <Box>
                  <Stack
                    direction="row"
                    spacing={1}
                    sx={{
                      flexWrap: "wrap",
                      gap: 1,
                      mb: 1
                    }}>
                    {contact.circles && contact.circles.length > 0 ? (
                      contact.circles.map((circle, index) => (
                        <Chip
                          key={index}
                          label={circle}
                          size="small"
                          color="primary"
                          onDelete={() => onDeleteCircle(circle)}
                        />
                      ))
                    ) : (
                      <Typography variant="caption" sx={{
                        color: "text.secondary"
                      }}>
                        {t('contactDetail.noCircles')}
                      </Typography>
                    )}
                  </Stack>
                  <Stack direction="row" useFlexGap spacing={1} sx={{ flexWrap: 'wrap', mt: 1 }}>
                    <Autocomplete
                      key={contact.circles?.length ?? 0}
                      size="small"
                      options={availableCircles.filter(c => !contact.circles?.includes(c))}
                      value={null}
                      onChange={(_, value) => {
                        if (value) {
                          onAddCircle(value);
                        }
                      }}
                      blurOnSelect
                      sx={{ flex: '1 1 200px', minWidth: 0 }}
                      renderInput={(params) => (
                        <TextField
                          {...params}
                          label={t('contacts.selectCircle')}
                          size="small"
                        />
                      )}
                    />
                    <TextField
                      size="small"
                      placeholder={t('contactDetail.newCircle')}
                      value={newCircleName}
                      onChange={(e) => onNewCircleNameChange(e.target.value)}
                      onKeyDown={(e) => {
                        // Enter that confirms an input-method composition (Chinese, Japanese) is not a submit.
                        if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                          onAddCircle();
                        }
                      }}
                      sx={{ flex: '1 1 120px', minWidth: 0 }}
                    />
                    <IconButton
                      size="small"
                      color="primary"
                      onClick={() => onAddCircle()}
                      disabled={!newCircleName.trim()}
                    >
                      <AddIcon />
                    </IconButton>
                  </Stack>
                </Box>
              ) : (
                // View Mode
                <Stack
                  direction="row"
                  spacing={1}
                  sx={{
                    flexWrap: "wrap",
                    gap: 1
                  }}>
                  {contact.circles && contact.circles.length > 0 ? (
                    contact.circles.map((circle, index) => (
                      <Chip key={index} label={circle} size="small" color="primary" />
                    ))
                  ) : (
                    <Typography variant="caption" sx={{
                      color: "text.secondary"
                    }}>
                      {t('contactDetail.noCircles')}
                    </Typography>
                  )}
                </Stack>
              )}
            </Box>
          </Box>
        </Box>
      </CardContent>
    </Card>
  );
}
