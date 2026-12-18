// Jellyfin parts of a watchlist title: who saw it ("Seen by"), the "from
// Jellyfin" status mark and the link to open it in Jellyfin.
import { useI18n } from '../../i18n';
import { formatShortDay } from '../../lib/format';
import { useMe } from '../../lib/session';
import type { Media, SeenBy } from '../../lib/types';
import { Icon } from '../../components/Icon';

/** "×2" when someone played it more than once, else "". */
export function playCountText(counts: number[]): string {
  let max = 0;
  for (const count of counts) max = Math.max(max, count);
  return max > 1 ? `×${max}` : '';
}

/** "Seen by Alex, Sam · Nov 12 · ×2". Unknown people are left out. */
export function SeenLine({ seen }: { seen?: SeenBy[] }) {
  const { t, locale } = useI18n();
  const me = useMe();
  if (!seen || seen.length === 0) return null;
  const names: string[] = [];
  for (const entry of seen) {
    const member = me.members.find((user) => user.id === entry.userId);
    if (member) names.push(member.displayName);
  }
  if (names.length === 0) return null;
  // Last played first: the first entry has the latest date.
  const parts = [t('seen.by', { names: names.join(', ') })];
  const last = seen[0].lastPlayedAt;
  if (last) parts.push(formatShortDay(new Date(last), locale));
  const plays = playCountText(seen.map((entry) => entry.playCount));
  if (plays) parts.push(plays);
  return (
    <span className="interest" data-testid="media-seen-by">
      <Icon name="check" size={14} /> {parts.join(' · ')}
    </span>
  );
}

/** True when the Jellyfin sync set the Watched status. */
export function watchedFromJellyfin(media: Media): boolean {
  return media.status === 'watched' && media.statusSetBy === 'jellyfin';
}

/** Link to the title in Jellyfin, or undefined without an address or an item id. */
export function jellyfinLink(media: Media, jellyfinUrl?: string): string | undefined {
  if (!jellyfinUrl || !media.jellyfinItemId) return undefined;
  return `${jellyfinUrl.replace(/\/+$/, '')}/web/#/details?id=${encodeURIComponent(media.jellyfinItemId)}`;
}
