import { Fragment } from 'react';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  Box,
  Typography,
  Paper,
  IconButton,
  Link
} from '@mui/material';
import {
  Timeline,
  TimelineItem,
  TimelineSeparator,
  TimelineConnector,
  TimelineContent,
  TimelineDot,
  TimelineOppositeContent
} from '@mui/lab';
import NoteIcon from '@mui/icons-material/Note';
import EventIcon from '@mui/icons-material/Event';
import EditIcon from '@mui/icons-material/Edit';
import DeleteIcon from '@mui/icons-material/Delete';
import NotificationsIcon from '@mui/icons-material/Notifications';
import CelebrationIcon from '@mui/icons-material/Celebration';
import { Note } from '../api/notes';
import { Activity } from '../api/activities';
import { ReminderCompletion } from '../api/reminders';
import { LifeEvent, lifeEventTypeKey } from '../api/lifeEvents';
import { useDateFormat } from '../DateFormatProvider';
import { contactDisplayName } from '../utils/contactName';
import { responsiveTimelineSx } from './timelineLayout';
import ItemImage from './ItemImage';

// instant: date is a real timestamp (shown by local day) rather than a date-only value.
// A life event's date is in the birthday format, so it may have no year.
export type TimelineEntry =
  | { type: 'note' | 'activity' | 'completion'; data: Note | Activity | ReminderCompletion; date: string; instant?: boolean }
  | { type: 'life_event'; data: LifeEvent; date: string; instant?: false };

/** Latest first; life events without a year have no place in time and come last. */
export function sortTimeline(items: TimelineEntry[]): TimelineEntry[] {
  const time = (item: TimelineEntry) => {
    const ms = new Date(item.date).getTime();
    return Number.isNaN(ms) ? -Infinity : ms;
  };
  return [...items].sort((a, b) => (time(b) === time(a) ? 0 : time(b) > time(a) ? 1 : -1));
}

interface ContactTimelineProps {
  timelineItems: TimelineEntry[];
  onEditItem: (type: 'note' | 'activity', item: Note | Activity) => void;
  onEditLifeEvent?: (event: LifeEvent) => void;
  onDeleteCompletion?: (completionId: number) => void;
}

export default function ContactTimeline({ timelineItems, onEditItem, onEditLifeEvent, onDeleteCompletion }: ContactTimelineProps) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { formatDate, formatDateRange, formatInstantDate, formatBirthday } = useDateFormat();

  const formatItemDate = (item: TimelineEntry) => {
    if (item.type === 'life_event') return formatBirthday(item.date);
    if (item.instant) return formatInstantDate(item.date);
    return item.type === 'activity' ? formatDateRange(item.date, (item.data as Activity).end_date) : formatDate(item.date);
  };

  if (timelineItems.length === 0) {
    return (
      <Typography variant="body2" sx={{
        color: "text.secondary"
      }}>
        {t('contactDetail.noActivity')}
      </Typography>
    );
  }

  return (
    <Timeline position="right" sx={responsiveTimelineSx}>
      {timelineItems.map((item, index) => {
        const isValidDate = item.type === 'life_event' || !isNaN(new Date(item.date).getTime());

        return (
          <TimelineItem key={`${item.type}-${item.data.ID}`}>
            <TimelineOppositeContent
              sx={{
                color: "text.secondary",
                flex: 0.3
              }}>
              <Typography variant="caption">
                {isValidDate ? formatItemDate(item) : (item.date || t('timeline.noDate'))}
              </Typography>
            </TimelineOppositeContent>
            <TimelineSeparator>
              <TimelineDot color={item.type === 'note' ? 'primary' : item.type === 'activity' ? 'secondary' : item.type === 'life_event' ? 'warning' : 'success'}>
                {item.type === 'note' ? <NoteIcon fontSize="small" /> :
                 item.type === 'activity' ? <EventIcon fontSize="small" /> :
                 item.type === 'life_event' ? <CelebrationIcon fontSize="small" /> :
                 <NotificationsIcon fontSize="small" />}
              </TimelineDot>
              {index < timelineItems.length - 1 && <TimelineConnector />}
            </TimelineSeparator>
            <TimelineContent sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
              <Paper
                elevation={1}
                sx={{
                  p: 1.5,
                  position: 'relative',
                  '&:hover .action-icon': {
                    opacity: 1
                  }
                }}
              >
                <Typography variant="subtitle2" sx={{ fontWeight: 500 }}>
                  {item.type === 'note' ? t('contactDetail.note') :
                   item.type === 'activity' ? (item.data as Activity).title :
                   item.type === 'life_event' ? t(lifeEventTypeKey(item.data.type), item.data.type) :
                   t('timeline.reminderCompleted')}
                </Typography>
                {!(item.type === 'life_event' && !item.data.note) && (
                  <Typography variant="body2" sx={{ mt: 1, whiteSpace: item.type === 'life_event' ? 'pre-wrap' : undefined }}>
                    {item.type === 'note'
                      ? (item.data as Note).content
                      : item.type === 'activity'
                      ? (item.data as Activity).description || t('contactDetail.noDescription')
                      : item.type === 'life_event'
                      ? item.data.note
                      : (item.data as ReminderCompletion).message}
                  </Typography>
                )}
                {(item.type === 'note' || item.type === 'activity') && (
                  <ItemImage
                    type={item.type === 'note' ? 'notes' : 'activities'}
                    id={item.data.ID}
                    image={(item.data as Note | Activity).image}
                  />
                )}
                {item.type === 'activity' && (item.data as Activity).location && (
                  <Typography
                    variant="caption"
                    sx={{
                      color: "text.secondary",
                      mt: 1,
                      display: 'block'
                    }}>
                    📍 {(item.data as Activity).location}
                  </Typography>
                )}
                {item.type === 'activity' && (item.data as Activity).contacts && (item.data as Activity).contacts!.length > 0 && (
                  <Box sx={{ mt: 1.5, display: 'flex', flexWrap: 'wrap', alignItems: 'center' }}>
                    <Typography
                      variant="caption"
                      sx={{
                        color: "text.secondary",
                        mr: 0.5
                      }}>
                      👥
                    </Typography>
                    {(item.data as Activity).contacts!.map((activityContact, idx) => (
                      <Fragment key={activityContact.ID}>
                        <Link
                          component="button"
                          variant="caption"
                          onClick={(e) => {
                            e.preventDefault();
                            navigate(`/contacts/${activityContact.ID}`);
                          }}
                          sx={{
                            cursor: 'pointer',
                            textDecoration: 'none',
                            '&:hover': { textDecoration: 'underline' }
                          }}
                        >
                          {contactDisplayName(activityContact, { nickname: true })}
                        </Link>
                        {idx < (item.data as Activity).contacts!.length - 1 && (
                          <Typography variant="caption" sx={{
                            color: "text.secondary"
                          }}>,&nbsp;</Typography>
                        )}
                      </Fragment>
                    ))}
                  </Box>
                )}

                {item.type === 'completion' ? (
                  <IconButton
                    className="action-icon"
                    size="small"
                    color="error"
                    aria-label={t('common.delete')}
                    onClick={() => onDeleteCompletion?.((item.data as ReminderCompletion).ID)}
                    sx={{
                      position: 'absolute',
                      top: 8,
                      right: 8,
                      opacity: 0,
                      transition: 'opacity 0.2s'
                    }}
                  >
                    <DeleteIcon fontSize="small" />
                  </IconButton>
                ) : (
                  <IconButton
                    className="action-icon"
                    size="small"
                    aria-label={t('common.edit')}
                    onClick={() => (item.type === 'life_event'
                      ? onEditLifeEvent?.(item.data)
                      : onEditItem(item.type as 'note' | 'activity', item.data as Note | Activity))}
                    sx={{
                      position: 'absolute',
                      top: 8,
                      right: 8,
                      opacity: 0,
                      transition: 'opacity 0.2s'
                    }}
                  >
                    <EditIcon fontSize="small" />
                  </IconButton>
                )}
              </Paper>
            </TimelineContent>
          </TimelineItem>
        );
      })}
    </Timeline>
  );
}
