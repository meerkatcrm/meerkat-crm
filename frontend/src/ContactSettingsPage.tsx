import { useTranslation } from 'react-i18next';
import { Box, Typography } from '@mui/material';
import CakeIcon from '@mui/icons-material/Cake';
import SelfContactSettings from './components/SelfContactSettings';
import ContactFieldSettings from './components/ContactFieldSettings';
import CustomFieldsSettings from './components/CustomFieldsSettings';
import CircleFilterSettings from './components/CircleFilterSettings';

// Everything that shapes how contacts look and behave.
export default function ContactSettingsPage() {
  const { t } = useTranslation();

  return (
    <Box sx={{ maxWidth: 1200, mx: 'auto', mt: 2, p: 2 }}>
      <Typography variant="h5" gutterBottom sx={{ mb: 1.5 }}>
        {t('nav.settings')} › {t('nav.contacts')}
      </Typography>

      <SelfContactSettings />

      <ContactFieldSettings />

      <CustomFieldsSettings />

      <CircleFilterSettings filter="birthday" icon={<CakeIcon fontSize="inherit" />} />
    </Box>
  );
}
