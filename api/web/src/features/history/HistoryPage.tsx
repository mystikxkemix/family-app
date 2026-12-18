// What the household watched in Jellyfin (GET history): a timeline grouped by
// month, filtered by person (or "together") and by kind.
import { useState } from 'react';
import { useI18n } from '../../i18n';
import { jellyfinApi } from '../../lib/api';
import { formatShortDay, formatShortDayRange } from '../../lib/format';
import { useLoader } from '../../lib/hooks';
import { useMe } from '../../lib/session';
import type { HistoryEntry, MediaKind } from '../../lib/types';
import { EmptyState, Loading, PageHeader, Segmented } from '../../components/ui';
import { Poster } from '../watchlist/Poster';
import { playCountText } from '../watchlist/Seen';

type KindFilter = MediaKind | 'all';

/** Entries of one month, in the order of the API (last played first). */
interface MonthGroup {
  key: string;
  label: string;
  entries: HistoryEntry[];
}

export function HistoryPage() {
  const { t, locale } = useI18n();
  const me = useMe();
  const [member, setMember] = useState('all');
  const [kind, setKind] = useState<KindFilter>('all');
  const history = useLoader(
    () =>
      jellyfinApi.history({
        member: member === 'all' ? undefined : member,
        kind: kind === 'all' ? undefined : kind,
      }),
    [member, kind],
  );

  const memberOptions = [{ value: 'all', label: t('history.all') }];
  for (const user of me.members) memberOptions.push({ value: user.id, label: user.displayName });
  memberOptions.push({ value: 'together', label: t('history.together') });

  const groups = groupByMonth(history.data ?? [], locale, t('history.noDate'));

  return (
    <section className="page">
      <PageHeader title={t('history.title')} />
      <div className="history-filters">
        <Segmented label={t('history.who')} value={member} onChange={setMember} options={memberOptions} />
        <Segmented
          label={t('history.kind')}
          value={kind}
          onChange={setKind}
          options={[
            { value: 'all', label: t('history.all') },
            { value: 'movie', label: t('history.movies') },
            { value: 'show', label: t('history.shows') },
          ]}
        />
      </div>
      {history.loading && <Loading />}
      {history.data && history.data.length === 0 && (
        <EmptyState icon="watchlist" title={t('history.emptyTitle')} body={t('history.emptyBody')} />
      )}
      {groups.map((group) => (
        <div key={group.key}>
          <h2 className="section-title">{group.label}</h2>
          <ul className="cards">
            {group.entries.map((entry) => (
              <HistoryRow key={entry.jellyfinItemId} entry={entry} />
            ))}
          </ul>
        </div>
      ))}
    </section>
  );
}

function HistoryRow({ entry }: { entry: HistoryEntry }) {
  const { t, tp, locale } = useI18n();
  const me = useMe();
  const names: string[] = [];
  for (const viewer of entry.viewers) {
    const user = me.members.find((member) => member.id === viewer.userId);
    if (user) names.push(user.displayName);
  }
  const parts: string[] = [];
  if (entry.kind === 'show' && entry.episodesSeen) {
    let text = tp('history.episodes', entry.episodesSeen);
    if (entry.lastPlayedAt) {
      const last = new Date(entry.lastPlayedAt);
      const first = entry.firstPlayedAt ? new Date(entry.firstPlayedAt) : last;
      text += `, ${formatShortDayRange(first, last, locale)}`;
    }
    parts.push(text);
  } else if (entry.lastPlayedAt) {
    parts.push(formatShortDay(new Date(entry.lastPlayedAt), locale));
  }
  const plays = playCountText(entry.viewers.map((viewer) => viewer.playCount));
  if (plays) parts.push(plays);

  return (
    <li className="card row-card" data-testid="history-entry">
      <div className="row-main">
        <Poster url={entry.posterUrl} kind={entry.kind} />
        <span className="row-text">
          <strong>
            {entry.title} {entry.year ? <span className="muted">{entry.year}</span> : null}
          </strong>
          {names.length > 0 && <span className="muted small">{names.join(', ')}</span>}
          {parts.length > 0 && <span className="muted small">{parts.join(' · ')}</span>}
          {entry.together && (
            <span className="badges">
              <span className="badge accent">{t('history.together')}</span>
            </span>
          )}
        </span>
      </div>
    </li>
  );
}

/** Groups by month of the last play (local time); entries without a date go last. */
function groupByMonth(entries: HistoryEntry[], locale: string, noDateLabel: string): MonthGroup[] {
  const format = new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric' });
  const groups: MonthGroup[] = [];
  const byKey = new Map<string, MonthGroup>();
  const undated: HistoryEntry[] = [];
  for (const entry of entries) {
    if (!entry.lastPlayedAt) {
      undated.push(entry);
      continue;
    }
    const date = new Date(entry.lastPlayedAt);
    const key = `${date.getFullYear()}-${date.getMonth()}`;
    let group = byKey.get(key);
    if (!group) {
      const label = format.format(date);
      group = { key, label: label.charAt(0).toUpperCase() + label.slice(1), entries: [] };
      byKey.set(key, group);
      groups.push(group);
    }
    group.entries.push(entry);
  }
  if (undated.length > 0) groups.push({ key: 'none', label: noDateLabel, entries: undated });
  return groups;
}
