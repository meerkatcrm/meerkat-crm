import { Box } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { useDateFormat } from '../DateFormatProvider';
import { endDateToSend } from '../utils/activityDates';
import DateField from './DateField';

interface ActivityDateFieldsProps {
  /** Both dates as the user types them, in their date format. */
  date: string;
  endDate: string;
  onChange: (dates: { date: string; endDate: string }) => void;
  dateError?: string;
  required?: boolean;
}

/** The date of an activity and, for one that spans several days, its optional last day. */
export default function ActivityDateFields({ date, endDate, onChange, dateError, required }: ActivityDateFieldsProps) {
  const { t } = useTranslation();
  const { parseDateInput } = useDateFormat();
  const firstDay = parseDateInput(date);
  const lastDay = parseDateInput(endDate);
  // While the date itself cannot be read, there is no day to measure the end date against.
  const endDateInvalid = lastDay === null || (firstDay !== null && endDateToSend(firstDay, lastDay) === undefined);

  return (
    <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))', gap: 2 }}>
      <DateField
        fullWidth
        required={required}
        label={t('activityDialog.date')}
        value={date}
        onChange={(next) => onChange({ date: next, endDate })}
        error={!!dateError}
        helperText={dateError}
      />
      <DateField
        fullWidth
        label={t('activityDialog.endDate')}
        value={endDate}
        onChange={(next) => onChange({ date, endDate: next })}
        error={endDateInvalid}
        helperText={endDateInvalid ? t('activityDialog.endDateError') : undefined}
      />
    </Box>
  );
}
