import { Box, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { components } from '../types/generated/api';
import { SearchGroupName, SearchResults, SearchSegment } from '../api/search';
import { useDateFormat } from '../DateFormatProvider';
import { CONTACT_FIELDS } from '../contactFields';

type Schemas = components['schemas'];

/** One result of the global search. */
export type SearchHit =
  | { group: 'contacts'; item: Schemas['SearchContact'] }
  | { group: 'notes'; item: Schemas['SearchNote'] }
  | { group: 'activities'; item: Schemas['SearchActivity'] }
  | { group: 'gifts'; item: Schemas['SearchGift'] };

export function hitsOf(results: SearchResults, group: SearchGroupName, max?: number): SearchHit[] {
  const items: SearchHit['item'][] = results[group]?.items ?? [];
  return items.slice(0, max).map((item) => ({ group, item }) as SearchHit);
}

export const searchPath = (term: string, group?: SearchGroupName, page = 1) =>
  `/search?${new URLSearchParams({ q: term, ...(group && { tab: group }), ...(page > 1 && { page: String(page) }) }).toString()}`;

/** Where a result opens: the contact (for a gift, the first of its contacts), or the list its note or activity is in, filtered by the term. */
export function hitPath(hit: SearchHit, term: string): string {
  const filtered = `?search=${encodeURIComponent(term)}`;
  switch (hit.group) {
    case 'contacts':
      return `/contacts/${hit.item.id}`;
    case 'notes':
      return hit.item.contact_id ? `/contacts/${hit.item.contact_id}` : `/notes${filtered}`;
    case 'activities':
      return `/activities${filtered}`;
    case 'gifts':
      return `/contacts/${hit.item.contacts[0]?.id}`;
  }
}

/** Text with the matched parts marked. */
function Marked({ segments }: { segments: SearchSegment[] | null }) {
  return (
    <>
      {(segments ?? []).map((s, i) =>
        s.match ? (
          <Box key={i} component="mark" sx={{ bgcolor: 'rgba(255, 213, 79, 0.6)', color: 'inherit' }}>
            {s.text}
          </Box>
        ) : (
          s.text
        )
      )}
    </>
  );
}

/** The two lines of a result: what was found, and where or when. */
export function SearchHitText({ hit }: { hit: SearchHit }) {
  const { t } = useTranslation();
  const { formatDate, formatDateRange } = useDateFormat();
  let primary: SearchSegment[] | null;
  let secondary: React.ReactNode[];
  switch (hit.group) {
    case 'contacts': {
      primary = hit.item.name;
      // Which field the text is from, where that is not plain to see
      const field = hit.item.detail_field;
      const labelKey =
        field === 'circles' ? 'contacts.circles' : CONTACT_FIELDS.find((f) => f.key === field && !['emails', 'phones'].includes(field))?.labelKey;
      const label = field === 'custom_field' ? hit.item.detail_name : labelKey && t(labelKey);
      secondary = [
        hit.item.detail?.length ? (
          <>
            {label && `${label}: `}
            <Marked segments={hit.item.detail} />
          </>
        ) : null,
        hit.item.archived ? t('contacts.archived') : null,
      ];
      break;
    }
    case 'notes':
      primary = hit.item.snippet;
      secondary = [formatDate(hit.item.date), hit.item.contact_name];
      break;
    case 'activities':
      primary = hit.item.title;
      secondary = [
        formatDateRange(hit.item.date, hit.item.end_date),
        (hit.item.contacts ?? []).join(', '),
        hit.item.snippet?.length ? <Marked segments={hit.item.snippet} /> : null,
      ];
      break;
    case 'gifts':
      primary = hit.item.title;
      secondary = [
        t(`gifts.statuses.${hit.item.status}`),
        hit.item.date ? formatDate(hit.item.date) : null,
        hit.item.contacts.map((c) => c.name).join(', '),
        hit.item.snippet?.length ? <Marked segments={hit.item.snippet} /> : null,
      ];
      break;
  }
  const details = secondary.filter(Boolean);
  return (
    <Box sx={{ minWidth: 0 }}>
      <Typography variant="body1" sx={{ overflowWrap: 'anywhere' }}>
        <Marked segments={primary} />
      </Typography>
      {details.length > 0 && (
        <Typography variant="caption" sx={{ color: 'text.secondary', display: 'block', overflowWrap: 'anywhere' }}>
          {details.map((detail, i) => (
            <span key={i}>
              {i > 0 && ' · '}
              {detail}
            </span>
          ))}
        </Typography>
      )}
    </Box>
  );
}
