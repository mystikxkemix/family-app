// Small pieces shared by the trip screens.
import { useState, type ReactNode } from 'react';
import { useI18n } from '../../i18n';
import { useMe, useSession } from '../../lib/session';
import type { OptionStatus, Trip } from '../../lib/types';
import { Icon } from '../../components/Icon';
import { formatNames } from '../../lib/format';
import { webLink } from './model';

/** The picture of a trip, or a gradient with its emoji. */
export function Cover({ trip, children, small }: { trip: Trip; children?: ReactNode; small?: boolean }) {
  const [broken, setBroken] = useState(false);
  const picture = broken ? undefined : webLink(trip.imageUrl);
  // The same trip keeps the same color.
  const tone = [...trip.id].reduce((sum, char) => sum + char.charCodeAt(0), 0) % 5;
  return (
    <div className={`trip-cover tone-${tone}${small ? ' small' : ''}`}>
      {picture ? (
        <img src={picture} alt="" loading="lazy" onError={() => setBroken(true)} />
      ) : (
        <span className="trip-cover-emoji" aria-hidden="true">
          {trip.emoji || '🧳'}
        </span>
      )}
      {children && <div className="trip-cover-text">{children}</div>}
    </div>
  );
}

/** Booked / chosen / still open. */
export function StateTag({ state, missing }: { state?: OptionStatus | 'estimated'; missing?: string }) {
  const { t } = useI18n();
  if (state === 'booked') return <span className="badge success">{t('trips.booked')}</span>;
  if (state === 'chosen') return <span className="badge accent">{t('trips.chosen')}</span>;
  if (state === 'estimated') return <span className="badge">{t('trips.estimated')}</span>;
  return <span className="badge warning">{missing}</span>;
}

/** The heart of the logged-in member, with who else likes it. */
export function Heart({ userIds, onToggle, compact }: { userIds: string[]; onToggle: (interested: boolean) => void; compact?: boolean }) {
  const { t, locale } = useI18n();
  const me = useMe();
  const { memberName } = useSession();
  const everyone = me.members.length > 1 && userIds.length >= me.members.length;
  const names: string = everyone ? t('interest.everyone') : formatNames(userIds.map((id) => memberName(id, t('common.someone'))), locale);
  const interested = userIds.includes(me.user.id);
  const label = interested ? t('interest.notForMe') : t('trips.want');
  return (
    <button
      type="button"
      className={`trip-heart keep-on-phone${interested ? ' active' : ''}`}
      aria-pressed={interested}
      aria-label={label}
      title={label}
      onClick={() => onToggle(!interested)}
    >
      <Icon name="heart" size={18} filled={interested} />
      {!compact && userIds.length > 0 && (
        <span className="trip-heart-names">
          {names}
        </span>
      )}
    </button>
  );
}

/** The 12 months, the good ones marked. */
export function MonthStrip({ months }: { months: number[] }) {
  const { t, locale } = useI18n();
  if (months.length === 0) return null;
  const narrow = new Intl.DateTimeFormat(locale, { month: 'narrow' });
  const long = new Intl.DateTimeFormat(locale, { month: 'long' });
  const names = months.map((month) => long.format(new Date(2000, month - 1, 1))).join(', ');
  return (
    <div className="month-strip" role="img" aria-label={`${t('trips.months')}: ${names}`}>
      {Array.from({ length: 12 }, (_, index) => (
        <span key={index} className={months.includes(index + 1) ? 'on' : ''}>
          {narrow.format(new Date(2000, index, 1))}
        </span>
      ))}
    </div>
  );
}

export function ExternalLink({ url, label, className = 'icon-button' }: { url: string; label: string; className?: string }) {
  const href = webLink(url);
  if (!href) return null;
  return (
    <a className={className} href={href} target="_blank" rel="noreferrer" aria-label={label} title={label}>
      <Icon name="link" size={18} />
      {className !== 'icon-button' && label}
    </a>
  );
}
