import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  Autocomplete,
  Button,
  Card,
  FormControl,
  FormControlLabel,
  IconButton,
  InputLabel,
  ListItemIcon,
  ListItemText,
  Menu,
  MenuItem,
  Select,
  Stack,
  Switch,
  TextField,
  ToggleButton,
  ToggleButtonGroup,
  useMediaQuery,
  useTheme,
} from '@mui/material';
import MoreVertIcon from '@mui/icons-material/MoreVert';
import CheckBoxIcon from '@mui/icons-material/CheckBox';
import CheckBoxOutlineBlankIcon from '@mui/icons-material/CheckBoxOutlineBlank';
import PersonAddIcon from '@mui/icons-material/PersonAdd';
import FileUploadIcon from '@mui/icons-material/FileUpload';
import CallMergeIcon from '@mui/icons-material/CallMerge';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutlined';

export type Density = 'comfortable' | 'compact';
export type FilterChange = string | string[] | ((current: string[]) => string[]);

interface ContactsToolbarProps {
  circles: string[];
  selectedCircles: string[];
  circleMatch: 'any' | 'all';
  sort: string;
  searching: boolean;
  showArchived: boolean;
  density: Density;
  onFilter: (key: string, values: FilterChange) => void;
  onSortChange: (sort: string) => void;
  onDensityChange: (density: Density) => void;
  onImport: () => void;
  onAdd: () => void;
}

export default function ContactsToolbar({
  circles, selectedCircles, circleMatch, sort, searching, showArchived,
  density, onFilter, onSortChange, onDensityChange, onImport, onAdd,
}: ContactsToolbarProps) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const isPhone = useMediaQuery(useTheme().breakpoints.down('sm'));
  const [menuAnchor, setMenuAnchor] = useState<HTMLElement | null>(null);
  const setShowArchived = (show: boolean) => onFilter('archived', show ? '1' : '');
  const selectSx = { minWidth: { xs: 0, sm: 150 }, flex: { xs: '1 1 100%', sm: 'none' } };

  // Buttons on a wide screen, one menu on a phone.
  const secondaryActions = [
    { icon: <CallMergeIcon />, label: t('contacts.duplicates.button'), onClick: () => navigate('/contacts/duplicates') },
    { icon: <DeleteOutlineIcon />, label: t('trash.title'), onClick: () => navigate('/contacts/trash') },
    { icon: <FileUploadIcon />, label: t('contacts.import.button', 'Import'), onClick: onImport },
  ];

  return (
    <Card variant="outlined" sx={{ mb: 2, p: 1.5 }}>
      <Stack
        direction="row"
        spacing={1.5}
        useFlexGap
        sx={{ mb: 1.5, alignItems: 'center', justifyContent: 'flex-end', flexWrap: 'wrap' }}
      >
        {!isPhone && secondaryActions.map(action => (
          <Button
            key={action.label}
            variant="outlined"
            startIcon={action.icon}
            onClick={action.onClick}
            sx={{ whiteSpace: 'nowrap' }}
          >
            {action.label}
          </Button>
        ))}
        <Button variant="contained" startIcon={<PersonAddIcon />} onClick={onAdd} sx={{ whiteSpace: 'nowrap' }}>
          {t('contacts.add.button')}
        </Button>
        {isPhone && (
          <>
            <IconButton
              aria-label={t('contacts.moreActions')}
              aria-haspopup="menu"
              onClick={e => setMenuAnchor(e.currentTarget)}
            >
              <MoreVertIcon />
            </IconButton>
            <Menu anchorEl={menuAnchor} open={Boolean(menuAnchor)} onClose={() => setMenuAnchor(null)}>
              {secondaryActions.map(action => (
                <MenuItem key={action.label} onClick={() => { setMenuAnchor(null); action.onClick(); }}>
                  <ListItemIcon>{action.icon}</ListItemIcon>
                  <ListItemText>{action.label}</ListItemText>
                </MenuItem>
              ))}
              {/* A checkable item, not a switch inside one: a menu item may hold no control of its own. */}
              <MenuItem role="menuitemcheckbox" aria-checked={showArchived} onClick={() => setShowArchived(!showArchived)}>
                <ListItemIcon>{showArchived ? <CheckBoxIcon /> : <CheckBoxOutlineBlankIcon />}</ListItemIcon>
                <ListItemText>{t('contacts.showArchived')}</ListItemText>
              </MenuItem>
            </Menu>
          </>
        )}
      </Stack>
      <Stack direction="row" spacing={1.5} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
        <Autocomplete
          multiple
          disableCloseOnSelect
          limitTags={3}
          size="small"
          options={[...new Set([...circles, ...selectedCircles])]}
          value={selectedCircles}
          // The change, not the list: value is the last rendered one and may be behind the URL
          onChange={(_, value, reason, details) => {
            const option = details?.option;
            if (!option) return onFilter('circle', value);
            onFilter('circle', current => reason === 'removeOption'
              ? current.filter(c => c !== option)
              : [...new Set([...current, option])]);
          }}
          renderInput={params => <TextField {...params} label={t('contacts.filterByCircle')} />}
          sx={{ flex: { xs: '1 1 100%', sm: '1 1 260px' }, minWidth: 0 }}
        />
        {selectedCircles.length > 1 && (
          <ToggleButtonGroup
            exclusive
            size="small"
            value={circleMatch}
            onChange={(_, value) => value && onFilter('match', value === 'all' ? 'all' : '')}
            aria-label={t('contacts.circleMatch.label')}
          >
            <ToggleButton value="any">{t('contacts.circleMatch.any')}</ToggleButton>
            <ToggleButton value="all">{t('contacts.circleMatch.all')}</ToggleButton>
          </ToggleButtonGroup>
        )}
        <FormControl sx={selectSx} size="small">
          <InputLabel id="sort-select-label">{t('contacts.sortBy')}</InputLabel>
          <Select
            labelId="sort-select-label"
            value={sort}
            label={t('contacts.sortBy')}
            onChange={e => onSortChange(e.target.value)}
          >
            {searching && <MenuItem value="relevance">{t('contacts.sort.relevance')}</MenuItem>}
            <MenuItem value="updated_at-desc">{t('contacts.sort.recentlyUpdated')}</MenuItem>
            <MenuItem value="id-desc">{t('contacts.sort.recentlyAdded')}</MenuItem>
            <MenuItem value="id-asc">{t('contacts.sort.oldestFirst')}</MenuItem>
            <MenuItem value="firstname-asc">{t('contacts.sort.nameAZ')}</MenuItem>
            <MenuItem value="firstname-desc">{t('contacts.sort.nameZA')}</MenuItem>
            <MenuItem value="lastname-asc">{t('contacts.sort.lastNameAZ')}</MenuItem>
            <MenuItem value="lastname-desc">{t('contacts.sort.lastNameZA')}</MenuItem>
            <MenuItem value="random-asc">{t('contacts.sort.random')}</MenuItem>
          </Select>
        </FormControl>
        {!isPhone && (
          <FormControlLabel
            control={<Switch checked={showArchived} onChange={e => setShowArchived(e.target.checked)} size="small" />}
            label={t('contacts.showArchived')}
            sx={{ m: 0, whiteSpace: 'nowrap' }}
          />
        )}
        <ToggleButtonGroup
          exclusive
          size="small"
          value={density}
          onChange={(_, value: Density | null) => value && onDensityChange(value)}
          aria-label={t('contacts.density.label')}
          sx={{ ml: 'auto' }}
        >
          <ToggleButton value="comfortable">{t('contacts.density.comfortable')}</ToggleButton>
          <ToggleButton value="compact">{t('contacts.density.compact')}</ToggleButton>
        </ToggleButtonGroup>
      </Stack>
    </Card>
  );
}
