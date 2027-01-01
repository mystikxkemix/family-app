import { useState } from 'react';
import { useI18n } from '../../i18n';
import { useMe, useSession } from '../../lib/session';
import { centsToInput, formatEuros, parseEuros } from '../../lib/format';
import { expenseCategories, type ExpenseCategory, type TripBudgetLine, type TripDetail, type TripExpense } from '../../lib/types';
import { Field, IconButton, Modal, SwipeRow } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { dayLabel, today } from './dates';
import { formatMoney, placeName, stayEmoji } from './model';
import { StateTag } from './parts';
import type { TripSend } from './useTrip';

const expenseEmoji: Record<ExpenseCategory, string> = {
  stay: stayEmoji,
  transport: '🚆',
  food: '🍽️',
  activity: '🎯',
  shopping: '🛍️',
  other: '💶',
};

/** The planned cost against the limit, then the real expenses. */
export function BudgetTab({ detail, send }: { detail: TripDetail; send: TripSend }) {
  const { t, locale } = useI18n();
  const { memberName } = useSession();
  const { budget, trip, expenses, legs } = detail;
  const [editing, setEditing] = useState<TripExpense | 'new'>();
  const money = (cents: number) => formatEuros(cents, locale);
  const name = (id: string) => memberName(id, t('common.someone'));

  // The bar is as long as the limit, or as the total when it is bigger.
  const scale = Math.max(budget.totalCents, budget.limitCents ?? 0, 1);
  const left = budget.limitCents === null ? undefined : budget.limitCents - budget.totalCents;

  const lineName = (line: TripBudgetLine): string => {
    if (line.kind === 'meals') return t('trips.meals');
    if (line.kind === 'sights') return t(line.state === 'booked' ? 'trips.bookedSights' : 'trips.placedSights');
    if (line.kind === 'stay') return t('trips.stayIn', { name: detail.stops.find((stop) => stop.id === line.refId)?.name ?? line.name });
    const leg = legs.find((item) => item.key === line.refId);
    return leg ? `${placeName(detail, leg.fromStopId, t('trips.home'))} → ${placeName(detail, leg.toStopId, t('trips.home'))}` : line.name;
  };

  const parts = [
    { state: 'booked' as const, cents: budget.bookedCents },
    { state: 'chosen' as const, cents: budget.chosenCents },
    { state: 'estimated' as const, cents: budget.estimatedCents },
  ];

  const remove = (expense: TripExpense) => {
    if (!window.confirm(t('trips.deleteOptionConfirm', { name: expense.label || t(`trips.expense.${expense.category}`) }))) return;
    setEditing(undefined);
    void send('DELETE', `expenses/${expense.id}`);
  };

  const sorted = [...expenses].sort((a, b) => b.date.localeCompare(a.date));

  return (
    <>
      <div className="card form-card">
        <div>
          <p className="budget-total">{money(budget.totalCents)}</p>
          <p className="muted small">
            {t('trips.plannedTotal')}
            {budget.limitCents !== null && ` · ${t('trips.limitOf', { amount: money(budget.limitCents) })}`}
            {left !== undefined && (
              <strong className={left < 0 ? 'over' : ''}> · {t(left < 0 ? 'trips.overBy' : 'trips.leftAmount', { amount: money(Math.abs(left)) })}</strong>
            )}
          </p>
        </div>
        <div className="budget-bar" role="img" aria-label={parts.map((part) => `${t(`trips.${part.state}`)} ${money(part.cents)}`).join(', ')}>
          {parts.map((part) => (
            <span key={part.state} className={part.state} style={{ width: `${(part.cents / scale) * 100}%` }} />
          ))}
        </div>
        <div className="budget-legend">
          {parts.map((part) => (
            <span key={part.state} className={`badge ${part.state === 'booked' ? 'success' : part.state === 'chosen' ? 'accent' : ''}`}>
              {t(`trips.${part.state}`)} {money(part.cents)}
            </span>
          ))}
        </div>
      </div>

      {budget.lines.length > 0 && (
        <ul className="card budget-lines">
          {budget.lines.map((line) => (
            <li key={`${line.kind}-${line.refId}-${line.state}`}>
              <span className="grow-text">{lineName(line)}</span>
              <StateTag state={line.state} />
              <strong>{money(line.amountCents)}</strong>
            </li>
          ))}
        </ul>
      )}

      <div className="trip-line">
        <h2 className="section-title">
          {t('trips.expenses')} · {money(budget.spentCents)}
        </h2>
        <IconButton icon="plus" label={t('trips.newExpense')} onClick={() => setEditing('new')} />
      </div>
      {expenses.length === 0 && <p className="muted small">{t('trips.noExpenses')}</p>}
      <ul className="cards">
        {sorted.map((expense) => (
          <SwipeRow key={expense.id} trailing={[{ label: t('common.delete'), icon: 'trash', tone: 'danger', onClick: () => remove(expense) }]}>
            <button type="button" className="row-main" onClick={() => setEditing(expense)}>
              <span className="emoji" aria-hidden="true">
                {expenseEmoji[expense.category]}
              </span>
              <span className="row-text grow-text">
                <strong>{expense.label || t(`trips.expense.${expense.category}`)}</strong>
                <span className="muted small">{[expense.date && dayLabel(expense.date, locale), t('trips.paidByName', { name: name(expense.paidBy) })].filter(Boolean).join(' · ')}</span>
              </span>
              <span className="expense-amount">
                <strong>{formatMoney(expense.amountCents, expense.currency, locale)}</strong>
                {expense.currency !== 'EUR' && <span className="muted tiny">{money(expense.amountEurCents)}</span>}
              </span>
            </button>
            <div className="row-actions">
              <button type="button" className="icon-button danger" aria-label={`${t('common.delete')}: ${expense.label || t(`trips.expense.${expense.category}`)}`} onClick={() => remove(expense)}>
                <Icon name="trash" size={18} />
              </button>
            </div>
          </SwipeRow>
        ))}
      </ul>

      {budget.spentCents > 0 && (
        <div className="card form-card">
          {budget.spentByUser.map((spent) => (
            <div key={spent.userId} className="trip-line">
              <span>{t('trips.spentBy', { name: name(spent.userId) })}</span>
              <strong>{money(spent.cents)}</strong>
            </div>
          ))}
          {budget.settlement.length === 0 && <p className="muted small">{t('trips.even')}</p>}
          {budget.settlement.map((transfer) => (
            <div key={`${transfer.fromUserId}-${transfer.toUserId}`} className="trip-line settlement">
              <span>{t('trips.owes', { from: name(transfer.fromUserId), to: name(transfer.toUserId) })}</span>
              <strong>{money(transfer.cents)}</strong>
            </div>
          ))}
        </div>
      )}

      {editing && <ExpenseSheet trip={trip} expense={editing === 'new' ? undefined : editing} send={send} onDelete={remove} onClose={() => setEditing(undefined)} />}
    </>
  );
}

function ExpenseSheet({
  trip,
  expense,
  send,
  onDelete,
  onClose,
}: {
  trip: TripDetail['trip'];
  expense?: TripExpense;
  send: TripSend;
  onDelete: (expense: TripExpense) => void;
  onClose: () => void;
}) {
  const { t, locale } = useI18n();
  const me = useMe();
  const [label, setLabel] = useState(expense?.label ?? '');
  const [category, setCategory] = useState<ExpenseCategory>(expense?.category ?? 'food');
  const [amount, setAmount] = useState(expense ? centsToInput(expense.amountCents, locale) : '');
  // During a trip abroad, the local currency is the usual one.
  const [currency, setCurrency] = useState(expense?.currency ?? trip.currency);
  const [date, setDate] = useState(expense?.date ?? today());
  const [paidBy, setPaidBy] = useState(expense?.paidBy ?? me.user.id);
  const [busy, setBusy] = useState(false);
  const cents = parseEuros(amount);
  const currencies = [...new Set(['EUR', trip.currency, currency])];

  const save = async () => {
    setBusy(true);
    const body: Record<string, unknown> = { label: label.trim(), category, amountCents: cents, date, paidBy };
    // The rate is stored with the expense: the currency is sent only when it changes.
    if (currency !== expense?.currency) body.currency = currency;
    const ok = await (expense ? send('PATCH', `expenses/${expense.id}`, body) : send('POST', 'expenses', body));
    setBusy(false);
    if (ok) onClose();
  };

  return (
    <Modal
      title={expense ? t('trips.editExpense') : t('trips.newExpense')}
      onClose={onClose}
      onSubmit={() => void save()}
      canSubmit={cents !== undefined && cents > 0}
      busy={busy}
      footer={
        expense && (
          <button type="button" className="button button-danger" onClick={() => onDelete(expense)}>
            <Icon name="trash" size={18} /> {t('common.delete')}
          </button>
        )
      }
    >
      <Field label={t('trips.label')}>
        <input value={label} onChange={(e) => setLabel(e.target.value)} maxLength={120} />
      </Field>
      <Field label={t('trips.amount')}>
        <input value={amount} onChange={(e) => setAmount(e.target.value)} inputMode="decimal" />
      </Field>
      <Field label={t('trips.currency')}>
        <select value={currency} onChange={(e) => setCurrency(e.target.value)}>
          {currencies.map((code) => (
            <option key={code} value={code}>
              {code}
            </option>
          ))}
        </select>
      </Field>
      <Field label={t('places.category')}>
        <select value={category} onChange={(e) => setCategory(e.target.value as ExpenseCategory)}>
          {expenseCategories.map((value) => (
            <option key={value} value={value}>
              {expenseEmoji[value]} {t(`trips.expense.${value}`)}
            </option>
          ))}
        </select>
      </Field>
      <Field label={t('trips.day')}>
        <input type="date" value={date} onChange={(e) => setDate(e.target.value)} />
      </Field>
      <Field label={t('trips.paidBy')}>
        <select value={paidBy} onChange={(e) => setPaidBy(e.target.value)}>
          {me.members.map((member) => (
            <option key={member.id} value={member.id}>
              {member.displayName}
            </option>
          ))}
        </select>
      </Field>
    </Modal>
  );
}
