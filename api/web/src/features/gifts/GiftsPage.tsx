import { useState } from 'react';
import { useI18n } from '../../i18n';
import { api } from '../../lib/api';
import { useLoader } from '../../lib/hooks';
import { useMe, useSession } from '../../lib/session';
import { centsToInput, parseEuros } from '../../lib/format';
import { giftStatuses, type Gift, type GiftInput, type GiftStatus } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { EmptyState, Field, IconButton, Loading, Modal, PageHeader, Segmented, SwipeRow, type SwipeAction } from '../../components/ui';
import { Icon, type IconName } from '../../components/Icon';

const currencies = ['EUR', 'USD', 'GBP', 'CHF'];
/** "For" select value of a gift for someone outside the household. */
const someoneElse = 'other';

/** A price in cents as money in the page language ("25,00 €", "$25.00"). */
function formatPrice(cents: number, currency: string, locale: string): string {
  try {
    return new Intl.NumberFormat(locale, { style: 'currency', currency }).format(cents / 100);
  } catch {
    // Unknown currency code: show the number and the code.
    return `${(cents / 100).toLocaleString(locale)} ${currency}`;
  }
}

interface GiftGroup {
  key: string;
  label: string;
  gifts: Gift[];
}

/** Gift ideas for family and friends. The API hides each gift from the person it is for. */
export function GiftsPage() {
  const { t, locale } = useI18n();
  const { memberName } = useSession();
  const { run } = useFeedback();
  const gifts = useLoader(() => api.get<Gift[]>('gifts'));
  const [status, setStatus] = useState<GiftStatus>('idea');
  const [editing, setEditing] = useState<Gift | 'new'>();

  // One group per person: a member, a free name, or "someone" (member left).
  const groups = new Map<string, GiftGroup>();
  for (const gift of gifts.data ?? []) {
    if (gift.status !== status) continue;
    const key = gift.forUserId ?? `name:${gift.forName ?? ''}`;
    let group = groups.get(key);
    if (!group) {
      const name = gift.forUserId ? memberName(gift.forUserId, '') : (gift.forName ?? '');
      group = { key, label: name ? t('gifts.for', { name }) : t('gifts.forSomeone'), gifts: [] };
      groups.set(key, group);
    }
    group.gifts.push(gift);
  }
  const sortedGroups = [...groups.values()].sort((a, b) => a.label.localeCompare(b.label, locale));

  const update = (gift: Gift, body: GiftInput) =>
    void run(async () => {
      const updated = await api.patch<Gift>(`gifts/${gift.id}`, body);
      gifts.setData((current) => current?.map((other) => (other.id === updated.id ? updated : other)));
    });

  const remove = (gift: Gift) => {
    if (!window.confirm(t('gifts.deleteConfirm', { title: gift.title }))) return;
    gifts.setData((current) => current?.filter((other) => other.id !== gift.id));
    void run(() => api.delete(`gifts/${gift.id}`));
  };

  return (
    <section className="page" data-testid="gifts-page">
      <PageHeader title={t('gifts.title')} actions={<IconButton icon="plus" label={t('gifts.new')} kind="primary" onClick={() => setEditing('new')} />} />
      <Segmented
        label={t('gifts.title')}
        value={status}
        onChange={setStatus}
        options={giftStatuses.map((value) => ({ value, label: t(`status.${value}`) }))}
      />
      {gifts.loading && <Loading />}
      {gifts.data && sortedGroups.length === 0 && <EmptyState icon="gifts" title={t('gifts.emptyTitle')} body={t('gifts.emptyBody')} />}
      {sortedGroups.map((group) => (
        <div key={group.key} data-testid="gift-group">
          <h2 className="section-title">{group.label}</h2>
          <ul className="cards">
            {group.gifts.map((gift) => (
              <SwipeRow
                key={gift.id}
                testId="gift-row"
                chevron
                leading={giftStatuses
                  .filter((value) => value !== gift.status)
                  .map((value) => ({
                    label: t(`status.${value}`),
                    icon: (value === 'bought' ? 'check' : value === 'given' ? 'gifts' : 'back') as IconName,
                    tone: (value === 'bought' ? 'success' : value === 'given' ? 'warning' : 'neutral') as SwipeAction['tone'],
                    onClick: () => update(gift, { status: value }),
                  }))}
                trailing={[
                  ...(gift.url
                    ? [{ label: t('gifts.linkShort'), icon: 'link' as const, tone: 'neutral' as const, onClick: () => window.open(gift.url, '_blank', 'noopener,noreferrer') }]
                    : []),
                  { label: t('common.delete'), icon: 'trash', tone: 'danger', onClick: () => remove(gift) },
                ]}
              >
                <button type="button" className="row-main" onClick={() => setEditing(gift)}>
                  <span className="row-text">
                    <strong>{gift.title}</strong>
                    {(gift.occasion !== '' || Boolean(gift.priceCents)) && (
                      <span className="muted small">
                        {[gift.occasion, gift.priceCents ? formatPrice(gift.priceCents, gift.currency, locale) : '']
                          .filter(Boolean)
                          .join(' · ')}
                      </span>
                    )}
                    {gift.note && <span className="muted small clamp">{gift.note}</span>}
                    <span className="badges">
                      <span className={`badge${gift.status === 'idea' ? '' : gift.status === 'bought' ? ' success' : ' accent'}`} data-testid="gift-status">
                        {t(`gifts.state.${gift.status}`)}
                      </span>
                      {gift.boughtBy && (
                        <span className="muted tiny" data-testid="gift-bought-by">
                          {t('gifts.boughtBy', { name: memberName(gift.boughtBy, t('common.someone')) })}
                        </span>
                      )}
                    </span>
                  </span>
                </button>
                <div className="row-actions">
                  {gift.url && (
                    <a className="icon-button" href={gift.url} target="_blank" rel="noopener noreferrer" aria-label={t('gifts.openLink')} title={t('gifts.openLink')} data-testid="gift-link">
                      <Icon name="link" size={18} />
                    </a>
                  )}
                  {gift.status !== 'bought' && (
                    <button type="button" className="icon-button" aria-label={t('gifts.markBought')} title={t('gifts.markBought')} onClick={() => update(gift, { status: 'bought' })} data-testid="gift-mark-bought">
                      <Icon name="check" size={18} />
                    </button>
                  )}
                  {gift.status !== 'given' && (
                    <button type="button" className="icon-button" aria-label={t('gifts.markGiven')} title={t('gifts.markGiven')} onClick={() => update(gift, { status: 'given' })} data-testid="gift-mark-given">
                      <Icon name="gifts" size={18} />
                    </button>
                  )}
                  {gift.status !== 'idea' && (
                    <button type="button" className="icon-button" aria-label={t('gifts.markIdea')} title={t('gifts.markIdea')} onClick={() => update(gift, { status: 'idea' })} data-testid="gift-mark-idea">
                      <Icon name="back" size={18} />
                    </button>
                  )}
                  <button type="button" className="icon-button" aria-label={t('common.edit')} title={t('common.edit')} onClick={() => setEditing(gift)} data-testid="gift-edit">
                    <Icon name="edit" size={18} />
                  </button>
                  <button type="button" className="icon-button danger" aria-label={t('common.delete')} onClick={() => remove(gift)} data-testid="gift-delete">
                    <Icon name="trash" size={18} />
                  </button>
                </div>
              </SwipeRow>
            ))}
          </ul>
        </div>
      ))}
      {editing && (
        <GiftEditor
          gift={editing === 'new' ? undefined : editing}
          defaultStatus={status}
          onClose={() => setEditing(undefined)}
          onSaved={gifts.reload}
        />
      )}
    </section>
  );
}

function GiftEditor({
  gift,
  defaultStatus,
  onClose,
  onSaved,
}: {
  gift?: Gift;
  /** A new gift starts in the tab the user is looking at. */
  defaultStatus: GiftStatus;
  onClose: () => void;
  onSaved: () => Promise<void>;
}) {
  const { t, locale } = useI18n();
  const me = useMe();
  const { run } = useFeedback();
  // Never yourself: the gift would be hidden from you.
  const others = me.members.filter((member) => member.id !== me.user.id);
  const initialFor = gift ? (gift.forUserId ?? someoneElse) : (others[0]?.id ?? someoneElse);
  const [forValue, setForValue] = useState(initialFor);
  const [forName, setForName] = useState(gift?.forName ?? '');
  const [title, setTitle] = useState(gift?.title ?? '');
  const [note, setNote] = useState(gift?.note ?? '');
  const [link, setLink] = useState(gift?.url ?? '');
  const [price, setPrice] = useState(gift?.priceCents ? centsToInput(gift.priceCents, locale) : '');
  const [currency, setCurrency] = useState(gift?.currency || 'EUR');
  const [occasion, setOccasion] = useState(gift?.occasion ?? '');
  const [busy, setBusy] = useState(false);

  // Empty price = no price (0 cents).
  const priceCents = parseEuros(price);
  // A gift for a member who left the household keeps its own option.
  const unknownMember = gift?.forUserId && !others.some((member) => member.id === gift.forUserId) ? gift.forUserId : undefined;
  const canSubmit = title.trim() !== '' && priceCents !== undefined && (forValue !== someoneElse || forName.trim() !== '');

  const save = async () => {
    setBusy(true);
    let url = link.trim();
    if (url && !url.includes('://')) url = `https://${url}`;
    const body: GiftInput = { title: title.trim(), note: note.trim(), url, currency, occasion: occasion.trim() };
    // Send the recipient only when it is new or changed: sending one removes the other.
    const recipientChanged = !gift || forValue !== initialFor || (forValue === someoneElse && forName.trim() !== gift.forName);
    if (recipientChanged) {
      if (forValue === someoneElse) body.forName = forName.trim();
      else body.forUserId = forValue;
    }
    // On edit, 0 removes the price; on create, no field means no price.
    if (gift || priceCents) body.priceCents = priceCents ?? 0;
    if (!gift) body.status = defaultStatus;
    const saved = await run(() => (gift ? api.patch(`gifts/${gift.id}`, body) : api.post('gifts', body)));
    setBusy(false);
    if (saved) {
      await onSaved();
      onClose();
    }
  };

  return (
    <Modal title={gift ? t('gifts.edit') : t('gifts.new')} onClose={onClose} onSubmit={() => void save()} canSubmit={canSubmit} busy={busy}>
      <Field label={t('gifts.forField')} hint={t('gifts.hiddenHint')}>
        <select value={forValue} onChange={(e) => setForValue(e.target.value)} data-testid="gift-for">
          {others.map((member) => (
            <option key={member.id} value={member.id}>
              {member.displayName}
            </option>
          ))}
          {unknownMember && <option value={unknownMember}>{t('common.someone')}</option>}
          <option value={someoneElse}>{t('gifts.someoneElse')}</option>
        </select>
      </Field>
      {forValue === someoneElse && (
        <Field label={t('gifts.forName')}>
          <input value={forName} onChange={(e) => setForName(e.target.value)} maxLength={40} data-testid="gift-for-name" />
        </Field>
      )}
      <Field label={t('gifts.titleField')}>
        <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={120} data-testid="gift-title" />
      </Field>
      <Field label={t('gifts.occasion')}>
        <input value={occasion} onChange={(e) => setOccasion(e.target.value)} maxLength={80} data-testid="gift-occasion" />
      </Field>
      <div className="two-columns">
        <Field label={t('gifts.price')}>
          <input value={price} onChange={(e) => setPrice(e.target.value)} inputMode="decimal" aria-invalid={priceCents === undefined} data-testid="gift-price" />
        </Field>
        <Field label={t('gifts.currency')}>
          <select value={currency} onChange={(e) => setCurrency(e.target.value)} data-testid="gift-currency">
            {/* Keep a currency set elsewhere (the iPhone app) that is not in the short list. */}
            {(currencies.includes(currency) ? currencies : [...currencies, currency]).map((code) => (
              <option key={code} value={code}>
                {code}
              </option>
            ))}
          </select>
        </Field>
      </div>
      <Field label={t('gifts.link')}>
        <input value={link} onChange={(e) => setLink(e.target.value)} maxLength={1000} inputMode="url" autoCapitalize="none" data-testid="gift-link-input" />
      </Field>
      <Field label={t('gifts.note')}>
        <textarea value={note} onChange={(e) => setNote(e.target.value)} rows={3} maxLength={1000} data-testid="gift-note" />
      </Field>
    </Modal>
  );
}
