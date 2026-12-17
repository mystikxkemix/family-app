import { useEffect, useState } from 'react';
import { useI18n } from '../../i18n';
import { api } from '../../lib/api';
import { centsToInput, formatEuros, fromInput, parseEuros, toDateInput } from '../../lib/format';
import type { BudgetExpense, BudgetLine, BudgetSpending } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Icon } from '../../components/Icon';

// Real spending of a month (issue #20). Entries are saved at once, apart from
// the month draft: adding one never touches unsaved changes of the month.
// The sums come from the server (results.spending), like on the iPhone.

/** The filter of the entries table: a line id, or "other". */
export type SpendingFilter = string | undefined;

/** The id of the amount field: the "Add spending" button of the header focuses it. */
export const spendingAmountId = 'budget-spending-amount';

/** Only card lines track spending (same rule as the server). */
export function tracksSpending(line: BudgetLine): boolean {
  return line.payment === 'card' && line.id !== '';
}

/** Bar color: accent under 90 %, warning from 90 %, danger above 100 %. */
export function spentLevel(spent: number, planned: number): { level: 'ok' | 'warn' | 'over'; percent: number } {
  if (planned <= 0) return { level: spent > 0 ? 'over' : 'ok', percent: spent > 0 ? 100 : 0 };
  const ratio = spent / planned;
  return { level: ratio > 1 ? 'over' : ratio >= 0.9 ? 'warn' : 'ok', percent: Math.min(100, Math.round(ratio * 100)) };
}

function SpentBar({ spent, planned }: { spent: number; planned: number }) {
  const { level, percent } = spentLevel(spent, planned);
  return (
    <div className={`spent-bar ${level}`}>
      <span style={{ width: `${percent}%` }} />
    </div>
  );
}

/** The "Spent" cell of a tracked line: "€410 / €600", a bar, a click filters the entries. */
export function SpentCell({ name, spent, planned, onShow }: { name: string; spent: number; planned: number; onShow: () => void }) {
  const { t, locale } = useI18n();
  const euros = (cents: number) => formatEuros(cents, locale);
  const { level } = spentLevel(spent, planned);
  return (
    <div className="spent">
      <span className={`spent-text small${level === 'over' ? ' over-text' : level === 'warn' ? ' warn-text' : ''}`}>
        <button type="button" className="spent-link" title={t('budget.showEntries', { name })} onClick={onShow}>
          {euros(spent)}
        </button>
        {' / '}
        {euros(planned)}
        {spent > planned && ` · ${t('budget.over', { amount: euros(spent - planned) })}`}
      </span>
      <SpentBar spent={spent} planned={planned} />
    </div>
  );
}

/** Summary card: card spending of the month against the plan. */
export function SpendingCard({ spending }: { spending: BudgetSpending }) {
  const { t, locale } = useI18n();
  const euros = (cents: number) => formatEuros(cents, locale);
  const left = spending.planned - spending.total;
  return (
    <div className="card budget-person budget-spending-card">
      <span className="muted small">{t('budget.spendingCard')}</span>
      <strong className="budget-transfer">{euros(spending.total)}</strong>
      <span className="muted tiny">{t('budget.spentOfPlanned', { planned: euros(spending.planned) })}</span>
      <SpentBar spent={spending.total} planned={spending.planned} />
      <dl className="budget-facts">
        <dt>{left < 0 ? t('budget.overShort') : t('budget.left')}</dt>
        <dd className={left < 0 ? 'negative' : ''}>{euros(Math.abs(left))}</dd>
        <dt>{t('budget.entries')}</dt>
        <dd>{spending.count}</dd>
      </dl>
    </div>
  );
}

/** "Thu 14 Jan" for a "YYYY-MM-DD" day. */
function formatEntryDate(date: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { weekday: 'short', day: 'numeric', month: 'short' }).format(fromInput(date));
}

/** Today when the month is the current one, else its first day. */
function defaultDate(month: string): string {
  const today = toDateInput(new Date());
  return today.startsWith(`${month}-`) ? today : `${month}-01`;
}

/** Last day of a "YYYY-MM" month, for the date field. */
function lastDay(month: string): string {
  const [year, number] = month.split('-').map(Number);
  return toDateInput(new Date(year, number, 0));
}

const lastLineKey = 'family.budget.lastLine';

/** The fields of an entry being added or edited (amount as typed). */
interface EntryForm {
  date: string;
  lineId: string;
  label: string;
  amount: string;
}

/** The inputs of an entry, placed by the caller (form row or table row). */
function entryFields({
  t,
  form,
  setForm,
  month,
  lines,
  amountId,
}: {
  t: ReturnType<typeof useI18n>['t'];
  form: EntryForm;
  setForm: (form: EntryForm) => void;
  month: string;
  lines: BudgetLine[];
  amountId?: string;
}) {
  const amountOk = (parseEuros(form.amount) ?? 0) > 0 || form.amount.trim() === '';
  return {
    date: (
      <input
        type="date"
        aria-label={t('budget.date')}
        required
        min={`${month}-01`}
        max={lastDay(month)}
        value={form.date}
        onChange={(event) => setForm({ ...form, date: event.target.value })}
      />
    ),
    line: (
      <select aria-label={t('budget.line')} value={form.lineId} onChange={(event) => setForm({ ...form, lineId: event.target.value })}>
        {lines.map((line) => (
          <option key={line.id} value={line.id}>
            {line.name}
          </option>
        ))}
        <option value="">{t('budget.other')}</option>
      </select>
    ),
    label: (
      <input
        aria-label={t('budget.label')}
        placeholder={t('budget.labelPlaceholder')}
        maxLength={100}
        value={form.label}
        onChange={(event) => setForm({ ...form, label: event.target.value })}
      />
    ),
    amount: (
      <input
        id={amountId}
        className="euro-input number"
        inputMode="decimal"
        placeholder="0 €"
        aria-label={t('budget.amount')}
        aria-invalid={!amountOk}
        value={form.amount}
        onChange={(event) => setForm({ ...form, amount: event.target.value })}
      />
    ),
  };
}

/** The body sent to the API, or undefined when the amount is not valid. */
function entryBody(form: EntryForm) {
  const amount = parseEuros(form.amount);
  if (!amount || amount <= 0 || !form.date) return undefined;
  return { date: form.date, lineId: form.lineId, label: form.label.trim(), amount };
}

/**
 * The "Spending" section: a form to add an entry, then the entries of the
 * month (newest first), filtered on one line when a "Spent" cell was clicked.
 */
export function SpendingSection({
  month,
  lines,
  spending,
  planned,
  expenses,
  filter,
  onFilter,
  onChanged,
}: {
  month: string;
  /** The lines of the saved month (a line of the draft has no id yet). */
  lines: BudgetLine[];
  spending: BudgetSpending;
  /** Monthly part of each line, by line id (the plan to compare with). */
  planned: Record<string, number>;
  expenses: BudgetExpense[];
  filter: SpendingFilter;
  onFilter: (filter: SpendingFilter) => void;
  onChanged: () => Promise<void>;
}) {
  const { t, tp, locale } = useI18n();
  const { run, showError } = useFeedback();
  const euros = (cents: number) => formatEuros(cents, locale);
  const tracked = lines.filter(tracksSpending);
  const trackedIds = new Set(tracked.map((line) => line.id));
  const savedLastLine = window.localStorage.getItem(lastLineKey) ?? '';
  const startLine = trackedIds.has(savedLastLine) ? savedLastLine : (tracked[0]?.id ?? '');
  const [form, setForm] = useState<EntryForm>({ date: defaultDate(month), lineId: startLine, label: '', amount: '' });
  const [busy, setBusy] = useState(false);
  const [editing, setEditing] = useState<string>();
  const [editForm, setEditForm] = useState<EntryForm>({ date: '', lineId: '', label: '', amount: '' });

  // Filtering on a line also picks it in the form.
  useEffect(() => {
    if (filter && filter !== 'other' && trackedIds.has(filter)) setForm((current) => ({ ...current, lineId: filter }));
  }, [filter]);

  const lineName = (lineId: string) => {
    if (lineId === '') return t('budget.other');
    return lines.find((line) => line.id === lineId)?.name ?? t('budget.deletedLine');
  };
  const shown = expenses.filter((expense) => {
    if (filter === undefined) return true;
    if (filter === 'other') return !trackedIds.has(expense.lineId);
    return expense.lineId === filter;
  });
  const shownTotal = shown.reduce((sum, expense) => sum + expense.amount, 0);

  const add = async () => {
    const body = entryBody(form);
    if (!body) {
      showError(t('budget.amountRequired'));
      return;
    }
    setBusy(true);
    try {
      await api.post<BudgetExpense>(`budget/months/${month}/expenses`, body);
      window.localStorage.setItem(lastLineKey, body.lineId);
      setForm({ ...form, label: '', amount: '' });
      await onChanged();
      document.getElementById(spendingAmountId)?.focus();
    } catch (error) {
      showError(error);
    } finally {
      setBusy(false);
    }
  };

  const startEdit = (expense: BudgetExpense) => {
    setEditing(expense.id);
    setEditForm({ date: expense.date, lineId: expense.lineId, label: expense.label, amount: centsToInput(expense.amount, locale) });
  };

  const saveEdit = (expense: BudgetExpense) => {
    const body = entryBody(editForm);
    if (!body) {
      showError(t('budget.amountRequired'));
      return;
    }
    void run(async () => {
      await api.patch<BudgetExpense>(`budget/months/${month}/expenses/${expense.id}`, body);
      setEditing(undefined);
      await onChanged();
    });
  };

  const remove = (expense: BudgetExpense) => {
    if (!window.confirm(t('budget.deleteEntryConfirm', { amount: euros(expense.amount) }))) return;
    void run(async () => {
      await api.delete(`budget/months/${month}/expenses/${expense.id}`);
      await onChanged();
    });
  };

  // Lines of the edit picker: the tracked ones, plus the entry's own line when
  // it is not tracked (so editing the amount does not move it).
  const editLines = (expense: BudgetExpense) => {
    const own = lines.find((line) => line.id === expense.lineId && !trackedIds.has(line.id));
    return own ? [...tracked, own] : tracked;
  };

  const addFields = entryFields({ t, form, setForm, month, lines: tracked, amountId: spendingAmountId });
  const filterLine = filter && filter !== 'other' ? lines.find((line) => line.id === filter) : undefined;
  const chip =
    filter === 'other'
      ? `${t('budget.other')} · ${euros(spending.other)}`
      : filterLine
        ? `${filterLine.name} · ${t('budget.spentOfLine', { spent: euros(spending.lines[filterLine.id] ?? 0), planned: euros(planned[filterLine.id] ?? 0) })}`
        : undefined;

  return (
    <>
      <div className="budget-spending-title" id="budget-spending">
        <h2 className="section-title">{t('budget.spending')}</h2>
        {chip && (
          <button type="button" className="filter-chip" title={t('budget.clearFilter')} aria-label={t('budget.clearFilter')} onClick={() => onFilter(undefined)}>
            {chip} ✕
          </button>
        )}
      </div>
      <div className="card budget-spending">
        <form
          className="budget-spending-form"
          onSubmit={(event) => {
            event.preventDefault();
            void add();
          }}
        >
          <label className="field">
            <span className="field-label">{t('budget.date')}</span>
            {addFields.date}
          </label>
          <label className="field">
            <span className="field-label">{t('budget.line')}</span>
            {addFields.line}
          </label>
          <label className="field">
            <span className="field-label">{t('budget.label')}</span>
            {addFields.label}
          </label>
          <label className="field">
            <span className="field-label">{t('budget.amount')}</span>
            {addFields.amount}
          </label>
          <button type="submit" className="button button-primary" disabled={busy}>
            {t('budget.add')}
          </button>
        </form>
        <div className="budget-table-wrap">
          <table className="budget-table budget-entries">
            <thead>
              <tr>
                <th>{t('budget.date')}</th>
                <th>{t('budget.line')}</th>
                <th>{t('budget.label')}</th>
                <th className="number">{t('budget.amount')}</th>
                <th>{t('budget.addedBy')}</th>
                <th aria-label={t('common.edit')} />
              </tr>
            </thead>
            <tbody>
              {shown.map((expense) => {
                if (editing === expense.id) {
                  const fields = entryFields({ t, form: editForm, setForm: setEditForm, month, lines: editLines(expense) });
                  return (
                    <tr key={expense.id} className="budget-entry-editing">
                      <td>{fields.date}</td>
                      <td>{fields.line}</td>
                      <td>{fields.label}</td>
                      <td className="number">{fields.amount}</td>
                      <td />
                      <td className="budget-entry-actions">
                        <button type="button" className="button button-primary button-compact" onClick={() => saveEdit(expense)}>
                          {t('common.save')}
                        </button>
                        <button type="button" className="button button-compact" onClick={() => setEditing(undefined)}>
                          {t('common.cancel')}
                        </button>
                      </td>
                    </tr>
                  );
                }
                return (
                  <tr key={expense.id}>
                    <td>{formatEntryDate(expense.date, locale)}</td>
                    <td>{lineName(expense.lineId)}</td>
                    <td>{expense.label || '-'}</td>
                    <td className="number">{euros(expense.amount)}</td>
                    <td className="muted">{expense.createdByName || t('budget.formerMember')}</td>
                    <td className="budget-entry-actions">
                      <button type="button" className="icon-button" aria-label={t('budget.editEntry')} title={t('budget.editEntry')} onClick={() => startEdit(expense)}>
                        <Icon name="edit" size={16} />
                      </button>
                      <button type="button" className="icon-button danger" aria-label={t('budget.deleteEntry')} title={t('budget.deleteEntry')} onClick={() => remove(expense)}>
                        <Icon name="trash" size={16} />
                      </button>
                    </td>
                  </tr>
                );
              })}
              {shown.length === 0 && (
                <tr>
                  <td colSpan={6} className="muted center">
                    {t('budget.noEntries')}
                  </td>
                </tr>
              )}
            </tbody>
            {shown.length > 0 && (
              <tfoot>
                <tr>
                  <th colSpan={3}>{tp('budget.entryCount', shown.length)}</th>
                  <td className="number">{euros(shownTotal)}</td>
                  <td colSpan={2} />
                </tr>
              </tfoot>
            )}
          </table>
        </div>
      </div>
    </>
  );
}
