import { Box, Typography, IconButton, Stack, Paper, Tooltip, Link } from '@mui/material';
import EditIcon from '@mui/icons-material/Edit';
import DeleteIcon from '@mui/icons-material/Delete';
import RedeemIcon from '@mui/icons-material/Redeem';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import { Link as RouterLink } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Gift, GIFT_STATUSES } from '../api/gifts';
import { useDateFormat } from '../DateFormatProvider';
import { useConfirm } from './ConfirmDialog';
import { contactDisplayName } from '../utils/contactName';

interface GiftListProps {
  gifts: Gift[];
  /** The contact whose page this is; the others a gift is for are named on it. */
  contactId: number;
  onEdit: (gift: Gift) => void;
  onDelete: (giftId: number) => void;
  onMarkGiven: (gift: Gift) => void;
}

// The server refuses script links; a link without a scheme would otherwise open inside the app.
const giftHref = (url: string) => (/^https?:\/\//i.test(url) ? url : `https://${url}`);

export default function GiftList({ gifts, contactId, onEdit, onDelete, onMarkGiven }: GiftListProps) {
  const { t } = useTranslation();
  const { formatDate } = useDateFormat();
  const { confirm, confirmDialog } = useConfirm();

  const handleDeleteClick = async (gift: Gift) => {
    const message = t('gifts.deleteMessage', { title: gift.title });
    if (await confirm({ message, confirmLabel: t('common.delete'), destructive: true })) {
      onDelete(gift.ID);
    }
  };

  if (gifts.length === 0) {
    return (
      <Typography variant="body2" color="text.secondary" sx={{ py: 2, textAlign: 'center' }}>
        {t('gifts.noGifts')}
      </Typography>
    );
  }

  return (
    <Stack spacing={2}>
      {GIFT_STATUSES.map((status) => {
        const group = gifts.filter((gift) => gift.status === status);
        if (group.length === 0) return null;
        return (
          <Box key={status} component="section" aria-label={t(`gifts.groups.${status}`)}>
            <Typography variant="overline" sx={{ color: 'text.secondary' }}>
              {t(`gifts.groups.${status}`)}
            </Typography>
            <Stack spacing={1.5}>
              {group.map((gift) => {
                const others = gift.contacts.filter((c) => c.ID !== contactId);
                return (
                  <Paper key={gift.ID} variant="outlined" sx={{ p: 2, '&:hover .action-buttons, &:focus-within .action-buttons': { opacity: 1 } }}>
                    <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
                      <Box sx={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
                        <Typography variant="subtitle1" sx={{ fontWeight: 500 }}>
                          {gift.title}
                        </Typography>
                        {gift.date && (
                          <Typography variant="caption" color="text.secondary" component="div">
                            {formatDate(gift.date)}
                          </Typography>
                        )}
                        {gift.description && (
                          <Typography variant="body2" sx={{ mt: 0.5, whiteSpace: 'pre-wrap' }}>
                            {gift.description}
                          </Typography>
                        )}
                        {gift.url && (
                          <Link
                            href={giftHref(gift.url)}
                            target="_blank"
                            rel="noopener noreferrer"
                            variant="body2"
                            underline="hover"
                            sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5, mt: 0.5 }}
                          >
                            {t('gifts.openLink')}
                            <OpenInNewIcon sx={{ fontSize: '0.9rem' }} />
                          </Link>
                        )}
                        {others.length > 0 && (
                          <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>
                            {t(status === 'received' ? 'gifts.alsoFrom' : 'gifts.alsoFor')}{' '}
                            {others.map((c, i) => (
                              <span key={c.ID}>
                                {i > 0 && ', '}
                                <Link component={RouterLink} to={`/contacts/${c.ID}`} underline="hover">
                                  {contactDisplayName(c)}
                                </Link>
                              </span>
                            ))}
                          </Typography>
                        )}
                      </Box>
                      <Box className="action-buttons" sx={{ display: 'flex', gap: 0.5, opacity: 0, transition: 'opacity 0.2s ease-in-out', '@media (hover: none)': { opacity: 1 } }}>
                        {status === 'idea' && (
                          <Tooltip title={t('gifts.markGiven')}>
                            <IconButton size="small" onClick={() => onMarkGiven(gift)} aria-label={t('gifts.markGiven')}>
                              <RedeemIcon fontSize="small" />
                            </IconButton>
                          </Tooltip>
                        )}
                        <IconButton size="small" onClick={() => onEdit(gift)} aria-label={t('common.edit')}>
                          <EditIcon fontSize="small" />
                        </IconButton>
                        <IconButton size="small" onClick={() => handleDeleteClick(gift)} aria-label={t('common.delete')} color="error">
                          <DeleteIcon fontSize="small" />
                        </IconButton>
                      </Box>
                    </Box>
                  </Paper>
                );
              })}
            </Stack>
          </Box>
        );
      })}
      {confirmDialog}
    </Stack>
  );
}
