import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Avatar, Box, Card, Checkbox, Chip, Link as MuiLink, Typography } from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import EmailIcon from '@mui/icons-material/EmailOutlined';
import PhoneIcon from '@mui/icons-material/Phone';
import type { Contact } from '../api/contacts';
import CircleDot from './CircleDot';
import type { ContactListNav } from '../contactListNav';
import { useDateFormat } from '../DateFormatProvider';
import { contactDisplayName, contactInitial } from '../utils/contactName';
import { mailtoHref, telHref } from '../utils/contactLinks';
import { matchedValue } from '../utils/matchedValue';
import { thumbnailSrc } from '../utils/thumbnail';

interface ContactRowProps {
  contact: Contact;
  compact: boolean;
  selected: boolean;
  isSelf: boolean;
  searchTerm: string;
  /** Circle colours, keyed by the lower-cased name */
  colors?: Map<string, string | undefined>;
  listNav?: ContactListNav;
  onToggle: (id: number) => void;
  onCircleClick: (circle: string) => void;
}

// Above the name link, which is stretched over the rest of the row
const raised = { position: 'relative', zIndex: 1 } as const;
const line = { display: 'flex', flexWrap: 'wrap', alignItems: 'center', columnGap: 1.5, rowGap: 0.5, minWidth: 0 } as const;
// Compact on a wide screen: every row has the same tracks, so the values line up down the
// list. Fixed or proportional only, never sized by content, which differs between rows.
const columns = 'minmax(0, 1.1fr) 11rem minmax(0, 2.3fr) minmax(0, 1.45fr) 8rem';

export default function ContactRow({
  contact, compact, selected, isSelf, searchTerm, colors, listNav, onToggle, onCircleClick,
}: ContactRowProps) {
  const { t } = useTranslation();
  const { formatInstantDate } = useDateFormat();
  const name = contactDisplayName(contact, { nickname: true });
  const circles = [...new Set(contact.circles ?? [])];
  const size = compact ? 32 : 48;
  // In the grid the wrappers disappear and their children become the columns
  const group = compact ? { ...line, display: { xs: 'flex', lg: 'contents' } } : line;

  const avatar = (checked: boolean) => (
    <Box sx={{ position: 'relative' }}>
      <Avatar src={thumbnailSrc(contact.photo_thumbnail)} sx={{ width: size, height: size, bgcolor: 'primary.main' }}>
        {contactInitial(contact)}
      </Avatar>
      <Avatar
        className="tick"
        aria-hidden
        sx={{ position: 'absolute', inset: 0, width: size, height: size, bgcolor: 'primary.dark', opacity: checked ? 1 : 0 }}
      >
        <CheckIcon fontSize={compact ? 'small' : 'medium'} />
      </Avatar>
    </Box>
  );

  const value = (kind: 'phones' | 'emails', hrefOf: (v: string) => string | undefined) => {
    let values = (contact[kind] ?? []).map((v: { value: string; display?: string }) => v.display || v.value);
    // A contact may hold only the single value, without a list entry
    const single = kind === 'phones' ? contact.phone : contact.email;
    if (values.length === 0 && single) values = [single];
    const shown = matchedValue(values, searchTerm);
    if (!shown) return null;
    const href = hrefOf(shown);
    const Icon = kind === 'phones' ? PhoneIcon : EmailIcon;
    return (
      // The column is named, so a contact without a number keeps its address in place
      <Typography variant="body2" sx={{ display: 'flex', alignItems: 'center', minWidth: 0, gridColumn: kind === 'phones' ? 2 : 3,
        // A number stays on one line; free text too long for the column still wraps
        ...(kind === 'phones' && shown.length <= 19 ? { whiteSpace: 'nowrap' } : { overflowWrap: 'anywhere' }),
      }}>
        {/* A number and an address are told apart at a glance: icon, and weight or colour */}
        <Icon sx={{ fontSize: '1rem', mr: 0.5, flexShrink: 0, color: kind === 'phones' ? 'secondary.main' : 'text.secondary' }} />
        {href ? (
          // The padding gives a finger a target of 24px, the least WCAG asks for.
          <MuiLink href={href} underline="hover" sx={{
              ...raised,
              display: 'inline-block',
              py: 0.25,
              ...(kind === 'phones' ? { fontWeight: 600, fontVariantNumeric: 'tabular-nums' } : { color: 'text.secondary' }),
            }}
          >{shown}</MuiLink>
        ) : shown}
        {values.length > 1 && (
          <Box component="span" data-more={kind} sx={{ ml: 0.5, flexShrink: 0, color: 'text.secondary' }}>+{values.length - 1}</Box>
        )}
      </Typography>
    );
  };

  return (
    <Card
      sx={{
        display: 'flex',
        alignItems: 'center',
        px: compact ? 0.5 : 1,
        bgcolor: contact.archived ? 'action.disabledBackground' : undefined,
        '&:hover': { bgcolor: 'action.hover' },
      }}
    >
      <Checkbox
        checked={selected}
        onChange={() => onToggle(contact.ID)}
        icon={avatar(false)}
        checkedIcon={avatar(true)}
        slotProps={{ input: { 'aria-label': name } }}
        sx={{
          p: 0.75,
          flexShrink: 0,
          // Without the query a tap leaves the tick on a touch screen, looking selected
          '@media (hover: hover)': { '&:hover .tick': { opacity: 1 } },
          '&.Mui-focusVisible .tick': { opacity: 1 },
        }}
      />
      <Box
        sx={{
          position: 'relative',
          flex: 1,
          minWidth: 0,
          display: compact ? { xs: 'flex', lg: 'grid' } : 'flex',
          gridTemplateColumns: columns,
          flexDirection: compact ? 'row' : 'column',
          flexWrap: compact ? 'wrap' : 'nowrap',
          alignItems: compact ? 'center' : 'stretch',
          columnGap: 2,
          rowGap: 0.5,
          py: compact ? 0.25 : 1.5,
          px: 1,
        }}
      >
        <Box sx={{ ...line, columnGap: 1 }}>
          <Typography
            component={Link}
            to={`/contacts/${contact.ID}`}
            state={{ listNav }}
            variant="body1"
            sx={{
              minWidth: 0,
              overflowWrap: 'anywhere',
              fontWeight: 500,
              color: 'inherit',
              textDecoration: 'none',
              '&::after': { content: '""', position: 'absolute', inset: 0 },
              '&:focus-visible::after': { outline: '2px solid', outlineColor: 'primary.main', borderRadius: 1 },
            }}
          >
            {name}
          </Typography>
          {isSelf && (
            <Chip label={t('contactDetail.self.badge')} size="small" color="primary" sx={{ height: 20, fontSize: '0.7rem' }} />
          )}
          {contact.archived && (
            <Chip label={t('contacts.archived')} size="small" sx={{ height: 20, fontSize: '0.7rem' }} />
          )}
        </Box>
        <Box sx={group}>
          {value('phones', telHref)}
          {value('emails', mailtoHref)}
        </Box>
        {/* Compact: takes the rest of the row, so the date reaches its right edge */}
        <Box sx={{ ...group, columnGap: 0.5, flexGrow: compact ? 1 : 0 }}>
          <Box sx={{ ...line, columnGap: 0.5, gridColumn: 4 }}>
            {circles.slice(0, 2).map(circle => (
              <Chip
                key={circle}
                label={circle}
                icon={colors?.has(circle.toLowerCase()) ? <CircleDot color={colors.get(circle.toLowerCase())} size={8} /> : undefined}
                size="small"
                variant="outlined"
                onClick={() => onCircleClick(circle)}
                sx={{ ...raised, height: 20, fontSize: '0.75rem' }}
              />
            ))}
            {circles.length > 2 && (
              <Typography variant="caption" data-more="circles" sx={{ color: 'text.secondary' }}>+{circles.length - 2}</Typography>
            )}
          </Box>
          {contact.UpdatedAt && (
            <Typography variant="caption" sx={{ gridColumn: 5, textAlign: 'right', ml: 'auto', color: 'text.secondary', whiteSpace: 'nowrap' }}>
              {t('contacts.updated', { date: formatInstantDate(contact.UpdatedAt) })}
            </Typography>
          )}
        </Box>
      </Box>
    </Card>
  );
}
