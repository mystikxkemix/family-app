import { useI18n } from '../../i18n';
import type { TripOption } from '../../lib/types';
import { Icon } from '../../components/Icon';
import { setInterest, setStatus } from './options';
import { ExternalLink, Heart, StateTag } from './parts';
import type { TripSend } from './useTrip';

/** The head and the buttons shared by the two comparisons. */
export function OptionHead({ option, send, onEdit }: { option: TripOption; send: TripSend; onEdit: () => void }) {
  const { t } = useI18n();
  return (
    <div className="trip-line">
      <Heart userIds={option.interestedUserIds} onToggle={(value) => setInterest(send, option, value)} />
      {option.status !== 'option' && <StateTag state={option.status} />}
      <span className="spacer" />
      <ExternalLink url={option.url} label={t('places.openWebsite')} />
      <button type="button" className="icon-button" aria-label={`${t('common.edit')}: ${option.name}`} title={t('common.edit')} onClick={onEdit}>
        <Icon name="edit" size={18} />
      </button>
    </div>
  );
}

/** Choose, mark booked, or undo. Nothing replaces a booked option. */
export function OptionButtons({
  option,
  bookedElsewhere,
  send,
  onBook,
}: {
  option: TripOption;
  bookedElsewhere: boolean;
  send: TripSend;
  onBook: () => void;
}) {
  const { t } = useI18n();
  const blocked = bookedElsewhere ? t('err.slot_booked') : undefined;
  return (
    <div className="option-buttons">
      {option.status === 'option' ? (
        <button type="button" className="button button-primary" disabled={bookedElsewhere} title={blocked} onClick={() => setStatus(send, option, 'chosen')}>
          {t('trips.choose')}
        </button>
      ) : (
        <button type="button" className="button" onClick={() => setStatus(send, option, option.status === 'booked' ? 'chosen' : 'option')}>
          {t(option.status === 'booked' ? 'trips.undoBooking' : 'trips.undoChoice')}
        </button>
      )}
      {option.status !== 'booked' && (
        <button type="button" className="button" disabled={bookedElsewhere} title={blocked} onClick={onBook}>
          {t('trips.markBooked')}
        </button>
      )}
    </div>
  );
}
