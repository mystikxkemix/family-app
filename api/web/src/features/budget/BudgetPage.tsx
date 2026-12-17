import { useEffect, useRef, useState } from 'react';
import { useI18n, type MessageKey } from '../../i18n';
import { api, ApiError } from '../../lib/api';
import { useLoader } from '../../lib/hooks';
import { useMe } from '../../lib/session';
import { formatEuros, formatMonth, formatRelative } from '../../lib/format';
import {
  budgetPayments,
  budgetSplits,
  type BudgetLine,
  type BudgetMemberView,
  type BudgetMonth,
  type BudgetExpense,
  type BudgetResults,
  type BudgetSpending,
  type BudgetSummary,
} from '../../lib/types';
import { useErrorText, useFeedback } from '../../components/Feedback';
import { EmptyState, IconButton, Loading, PageHeader } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { EuroInput } from './EuroInput';
import { computeBudget, lineKey } from './compute';
import { SpendingCard, SpendingSection, SpentCell, spendingAmountId, tracksSpending, type SpendingFilter } from './Spending';

/** The longest "every N months" the API accepts. */
const maxEvery = 24;

/** Text for "every N months": "/month", "/quarter", "/year" or "every N months". */
function useEveryLabel() {
  const { t } = useI18n();
  return (every: number) => {
    if (every === 1 || every === 3 || every === 12) return t(`budget.every.${every}` as MessageKey);
    return t('budget.everyN', { count: every });
  };
}

/**
 * The household budget: one page per month with the salaries, the split ratio
 * and the shared expenses. Only users with canSeeBudget see it (the API checks
 * it too).
 */
export function BudgetPage() {
  const { t, locale } = useI18n();
  const { run, showError } = useFeedback();
  const errorText = useErrorText();
  const months = useLoader(() => api.get<BudgetSummary[]>('budget/months'));
  const [selected, setSelected] = useState<string>();
  const [creating, setCreating] = useState(false);
  // Set by the editor: switching month asks first when there are unsaved changes.
  const dirty = useRef(false);

  const list = months.data ?? [];
  // The chosen month, or the newest one (also when the chosen one was deleted).
  const current = list.some((month) => month.month === selected) ? selected : list[0]?.month;

  const select = (month: string) => {
    if (month === current) return;
    if (dirty.current && !window.confirm(t('budget.leaveConfirm'))) return;
    dirty.current = false;
    setSelected(month);
  };

  const createMonth = async () => {
    if (dirty.current && !window.confirm(t('budget.leaveConfirm'))) return;
    setCreating(true);
    try {
      const created = await api.post<BudgetMonth>('budget/months', {});
      dirty.current = false;
      await months.reload();
      setSelected(created.month);
    } catch (error) {
      if (error instanceof ApiError && error.code === 'conflict') showError(t('budget.monthExists'));
      else showError(error);
    } finally {
      setCreating(false);
    }
  };

  const deleteMonth = (month: string) => {
    if (!window.confirm(t('budget.deleteConfirm', { month: formatMonth(month, locale) }))) return;
    void run(async () => {
      await api.delete(`budget/months/${month}`);
      dirty.current = false;
      setSelected(undefined);
      await months.reload();
    });
  };

  // "Add spending": go to the form of the Spending section.
  const focusSpending = () => {
    const amount = document.getElementById(spendingAmountId);
    amount?.scrollIntoView({ behavior: 'smooth', block: 'center' });
    amount?.focus({ preventScroll: true });
  };

  return (
    <section className="page budget-page">
      <PageHeader
        title={t('budget.title')}
        actions={
          list.length > 0 && (
            <>
              <IconButton icon="plus" label={t('budget.addSpending')} kind="primary" compact onClick={focusSpending} />
              <IconButton icon="plus" label={t('budget.newMonth')} compact disabled={creating} onClick={() => void createMonth()} />
            </>
          )
        }
      />
      {months.loading && <Loading />}
      {months.error !== undefined && !months.data && <p className="error">{errorText(months.error)}</p>}
      {months.data && list.length === 0 && (
        <EmptyState
          icon="budget"
          title={t('budget.emptyTitle')}
          body={t('budget.emptyBody')}
          action={
            <button type="button" className="button button-primary" disabled={creating} onClick={() => void createMonth()}>
              {t('budget.start')}
            </button>
          }
        />
      )}
      {current && (
        <>
          <div className="budget-month-bar">
            <select className="capitalize" aria-label={t('budget.month')} value={current} onChange={(event) => select(event.target.value)}>
              {list.map((month) => (
                <option key={month.month} value={month.month}>
                  {formatMonth(month.month, locale)}
                </option>
              ))}
            </select>
            <IconButton icon="trash" label={t('budget.deleteMonth')} kind="danger" compact onClick={() => deleteMonth(current)} />
          </div>
          <MonthEditor
            key={current}
            month={current}
            onDirtyChange={(value) => {
              dirty.current = value;
            }}
            onSaved={months.reload}
          />
          <History months={list} current={current} onSelect={select} />
        </>
      )}
    </section>
  );
}

/** What the user edits; the rest of the month comes from the server. */
interface Draft {
  members: BudgetMemberView[];
  lines: BudgetLine[];
  note: string;
  /** updatedAt of the month this draft started from (sent back on save). */
  updatedAt: string;
}

function toDraft(month: BudgetMonth): Draft {
  return { members: month.members, lines: month.lines, note: month.note, updatedAt: month.updatedAt };
}

function MonthEditor({ month, onDirtyChange, onSaved }: { month: string; onDirtyChange: (dirty: boolean) => void; onSaved: () => Promise<void> }) {
  const { t, locale } = useI18n();
  const me = useMe();
  const { showError, showInfo } = useFeedback();
  const errorText = useErrorText();
  const loaded = useLoader(() => api.get<BudgetMonth>(`budget/months/${month}`), [month]);
  const expenses = useLoader(() => api.get<BudgetExpense[]>(`budget/months/${month}/expenses`), [month]);
  const [filter, setFilter] = useState<SpendingFilter>();
  const [draft, setDraft] = useState<Draft>();
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState(false);

  // Follow the server while nothing is edited (the loader refreshes on focus
  // and every 30 s). Once edited, the draft stays until saved or discarded.
  useEffect(() => {
    if (loaded.data && !dirty) setDraft(toDraft(loaded.data));
  }, [loaded.data, dirty]);

  useEffect(() => onDirtyChange(dirty), [dirty, onDirtyChange]);

  // Closing the tab with unsaved changes asks first.
  useEffect(() => {
    if (!dirty) return;
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [dirty]);

  if (!draft || !loaded.data) {
    return loaded.error !== undefined ? <p className="error">{errorText(loaded.error)}</p> : <Loading />;
  }

  const edit = (change: Partial<Draft>) => {
    setDraft({ ...draft, ...change });
    setDirty(true);
  };
  const editMember = (index: number, change: Partial<BudgetMemberView>) =>
    edit({ members: draft.members.map((member, i) => (i === index ? { ...member, ...change } : member)) });
  const editLine = (index: number, change: Partial<BudgetLine>) =>
    edit({ lines: draft.lines.map((line, i) => (i === index ? { ...line, ...change } : line)) });

  // The server numbers when nothing changed, else a live preview.
  const results: BudgetResults = dirty ? computeBudget(draft.members, draft.lines) : loaded.data.results;
  const percentSum = draft.members.reduce((sum, member) => sum + member.percent, 0);
  const percentOk = draft.members.length === 0 || percentSum === 100;
  const namesOk = draft.lines.every((line) => line.name.trim() !== '');
  // Someone else saved while this page was being edited: the save will be refused.
  const stale = dirty && loaded.data.updatedAt !== draft.updatedAt;

  const save = async () => {
    setBusy(true);
    try {
      const body = {
        members: draft.members.map(({ userId, percent, salary, extra }) => ({ userId, percent, salary, extra })),
        lines: draft.lines.map((line) => ({ ...line, name: line.name.trim() })),
        note: draft.note.trim(),
        updatedAt: draft.updatedAt,
      };
      const saved = await api.put<BudgetMonth>(`budget/months/${month}`, body);
      loaded.setData(saved);
      setDirty(false);
      showInfo(t('common.saved'));
      await onSaved();
    } catch (error) {
      if (error instanceof ApiError && error.code === 'conflict') {
        showError(t('budget.conflict'));
        await loaded.reload();
        setDirty(false);
      } else {
        showError(error);
      }
    } finally {
      setBusy(false);
    }
  };

  // A spending entry changed: reload the sums and the entries. The draft stays
  // (the month itself did not change on the server).
  const reloadSpending = async () => {
    await Promise.all([loaded.reload(), expenses.reload(), onSaved()]);
  };
  const showLine = (lineId: string) => {
    setFilter(lineId);
    document.getElementById('budget-spending')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
  };
  const spending = loaded.data.results.spending;

  const discard = () => {
    setDirty(false);
    void loaded.reload();
  };

  // Budget users of the household who are not in this month yet.
  const addable = me.members.filter((user) => user.canSeeBudget && !draft.members.some((member) => member.userId === user.id));
  const updatedBy = me.members.find((user) => user.id === loaded.data?.updatedBy)?.displayName;

  return (
    <>
      <Summary members={draft.members} results={results} spending={spending} />
      {updatedBy && (
        <p className="muted small budget-updated">
          {t('budget.updated', { when: formatRelative(new Date(loaded.data.updatedAt), locale), name: updatedBy })}
        </p>
      )}

      <h2 className="section-title">{t('budget.members')}</h2>
      <div className="card budget-members">
        {draft.members.map((member, index) => (
          <div key={member.userId} className="budget-member-row">
            <div className="budget-member-name">
              <strong>{member.displayName || t('common.someone')}</strong>
              {member.former && <span className="badge">{t('budget.former')}</span>}
            </div>
            <label className="field">
              <span className="field-label">{t('budget.percent')}</span>
              <input
                type="number"
                min={0}
                max={100}
                step={1}
                inputMode="numeric"
                value={member.percent}
                onChange={(event) => editMember(index, { percent: Math.min(100, Math.max(0, Math.round(Number(event.target.value) || 0))) })}
              />
            </label>
            <label className="field">
              <span className="field-label">{t('budget.salary')}</span>
              <EuroInput label={t('budget.salary')} value={member.salary} onChange={(salary) => editMember(index, { salary })} />
            </label>
            <label className="field">
              <span className="field-label">{t('budget.extra')}</span>
              <EuroInput label={t('budget.extra')} value={member.extra} onChange={(extra) => editMember(index, { extra })} />
            </label>
            <button
              type="button"
              className="icon-button danger"
              aria-label={t('budget.removeMember', { name: member.displayName })}
              title={t('budget.removeMember', { name: member.displayName })}
              onClick={() => edit({ members: draft.members.filter((_, i) => i !== index) })}
            >
              <Icon name="trash" size={18} />
            </button>
          </div>
        ))}
        {!percentOk && <p className="warning">{t('budget.percentSum', { sum: percentSum })}</p>}
        {addable.length > 0 && (
          <select
            className="compact-select"
            aria-label={t('budget.addMember')}
            value=""
            onChange={(event) => {
              const user = addable.find((other) => other.id === event.target.value);
              if (user) edit({ members: [...draft.members, { userId: user.id, displayName: user.displayName, percent: 0, salary: 0, extra: 0 }] });
            }}
          >
            <option value="">{t('budget.addMember')}</option>
            {addable.map((user) => (
              <option key={user.id} value={user.id}>
                {user.displayName}
              </option>
            ))}
          </select>
        )}
      </div>

      <h2 className="section-title">{t('budget.lines')}</h2>
      <LinesTable draft={draft} results={results} spending={spending} planned={loaded.data.results.monthly} onShowLine={showLine} editLine={editLine} edit={edit} />

      {spending && (
        <SpendingSection
          key={month}
          month={month}
          lines={loaded.data.lines}
          spending={spending}
          planned={loaded.data.results.monthly}
          expenses={expenses.data ?? []}
          filter={filter}
          onFilter={setFilter}
          onChanged={reloadSpending}
        />
      )}

      <h2 className="section-title">{t('budget.note')}</h2>
      <textarea aria-label={t('budget.note')} value={draft.note} rows={3} maxLength={1000} onChange={(event) => edit({ note: event.target.value })} />

      {dirty && (
        <div className="budget-savebar card">
          {stale ? (
            <span className="small budget-savebar-text warning-text">{t('budget.staleWarning')}</span>
          ) : (
            <span className="small muted budget-savebar-text">{t('budget.unsaved')}</span>
          )}
          {!namesOk && <span className="small warning-text">{t('budget.lineNameRequired')}</span>}
          <button type="button" className="button" onClick={discard} disabled={busy}>
            {stale ? t('budget.loadTheirs') : t('budget.discard')}
          </button>
          <button type="button" className="button button-primary" onClick={() => void save()} disabled={busy || !percentOk || !namesOk}>
            {t('common.save')}
          </button>
        </div>
      )}
    </>
  );
}

/** Each member's monthly transfer (big), then the totals by payment type. */
function Summary({ members, results, spending }: { members: BudgetMemberView[]; results: BudgetResults; spending?: BudgetSpending }) {
  const { t, locale } = useI18n();
  const euros = (cents: number) => formatEuros(cents, locale);
  return (
    <div className="budget-summary">
      {members.map((member, index) => {
        const result = results.members[index];
        if (!result) return null;
        return (
          <div key={member.userId} className="card budget-person">
            <span className="muted small">{member.displayName || t('common.someone')}</span>
            <strong className="budget-transfer" title={t('budget.transferHint')}>
              {euros(result.transfer)}
            </strong>
            <span className="muted tiny">{t('budget.transferMonthly')}</span>
            <dl className="budget-facts">
              <dt>{t('budget.share')}</dt>
              <dd>{euros(result.share)}</dd>
              {member.extra > 0 && (
                <>
                  <dt>{t('budget.extra')}</dt>
                  <dd>{euros(member.extra)}</dd>
                </>
              )}
              <dt>{t('budget.salary')}</dt>
              <dd>{euros(member.salary)}</dd>
              <dt>{t('budget.left')}</dt>
              <dd className={result.left < 0 ? 'negative' : ''}>{euros(result.left)}</dd>
            </dl>
          </div>
        );
      })}
      <div className="card budget-person">
        <span className="muted small">{t('budget.totals')}</span>
        <strong className="budget-transfer">{euros(results.total)}</strong>
        <span className="muted tiny">{t('budget.total')}</span>
        <dl className="budget-facts">
          <dt>{t('budget.card')}</dt>
          <dd>{euros(results.card)}</dd>
          <dt>{t('budget.transfers')}</dt>
          <dd>{euros(results.transfer)}</dd>
          <dt>{t('budget.savings')}</dt>
          <dd>{euros(results.savings)}</dd>
        </dl>
      </div>
      {spending && <SpendingCard spending={spending} />}
    </div>
  );
}

/** The expenses, like a spreadsheet: one row per line, one column per member. */
function LinesTable({
  draft,
  results,
  spending,
  planned,
  onShowLine,
  editLine,
  edit,
}: {
  draft: Draft;
  results: BudgetResults;
  /** Server sums of the saved month; a line added in the draft has none yet. */
  spending?: BudgetSpending;
  /** Monthly parts of the saved month: the plan the spending is compared with. */
  planned: Record<string, number>;
  onShowLine: (lineId: string) => void;
  editLine: (index: number, change: Partial<BudgetLine>) => void;
  edit: (change: Partial<Draft>) => void;
}) {
  const { t, locale } = useI18n();
  const everyLabel = useEveryLabel();
  const euros = (cents: number) => formatEuros(cents, locale);

  const addLine = () =>
    edit({ lines: [...draft.lines, { id: '', name: '', amount: 0, every: 1, split: 'ratio', payment: 'transfer' }] });

  return (
    <div className="card budget-lines">
      <div className="budget-table-wrap">
        <table className="budget-table">
          <thead>
            <tr>
              <th>{t('budget.lineName')}</th>
              <th className="number">{t('budget.amount')}</th>
              <th>{t('budget.every')}</th>
              <th className="number">{t('budget.monthly')}</th>
              <th>{t('budget.split')}</th>
              <th>{t('budget.payment')}</th>
              {draft.members.map((member) => (
                <th key={member.userId} className="number">
                  {member.displayName || t('common.someone')}
                </th>
              ))}
              {spending && <th>{t('budget.spent')}</th>}
              <th aria-label={t('common.delete')} />
            </tr>
          </thead>
          <tbody>
            {draft.lines.map((line, index) => {
              const key = lineKey(line, index);
              return (
                <tr key={line.id || `new-${index}`}>
                  <td>
                    <input
                      className="budget-name-input"
                      value={line.name}
                      maxLength={80}
                      placeholder={t('budget.newLine')}
                      aria-label={t('budget.lineName')}
                      aria-invalid={line.name.trim() === ''}
                      onChange={(event) => editLine(index, { name: event.target.value })}
                    />
                  </td>
                  <td>
                    <EuroInput className="number" label={t('budget.amount')} value={line.amount} onChange={(amount) => editLine(index, { amount })} />
                  </td>
                  <td>
                    <select aria-label={t('budget.every')} value={line.every} onChange={(event) => editLine(index, { every: Number(event.target.value) })}>
                      {Array.from({ length: maxEvery }, (_, i) => i + 1).map((every) => (
                        <option key={every} value={every}>
                          {everyLabel(every)}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td className="number">{euros(results.monthly[key] ?? 0)}</td>
                  <td>
                    <select aria-label={t('budget.split')} value={line.split} onChange={(event) => editLine(index, { split: event.target.value as BudgetLine['split'] })}>
                      {budgetSplits.map((split) => (
                        <option key={split} value={split}>
                          {t(`budget.split.${split}`)}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td>
                    <select aria-label={t('budget.payment')} value={line.payment} onChange={(event) => editLine(index, { payment: event.target.value as BudgetLine['payment'] })}>
                      {budgetPayments.map((payment) => (
                        <option key={payment} value={payment}>
                          {t(`budget.payment.${payment}`)}
                        </option>
                      ))}
                    </select>
                  </td>
                  {draft.members.map((member, i) => (
                    <td key={member.userId} className="number">
                      {euros(results.members[i]?.lines[key] ?? 0)}
                    </td>
                  ))}
                  {spending && (
                    <td>
                      {tracksSpending(line) && line.id in spending.lines ? (
                        <SpentCell name={line.name} spent={spending.lines[line.id]} planned={planned[line.id] ?? 0} onShow={() => onShowLine(line.id)} />
                      ) : (
                        <span className="muted">-</span>
                      )}
                    </td>
                  )}
                  <td>
                    <button
                      type="button"
                      className="icon-button danger"
                      aria-label={t('budget.deleteLine', { name: line.name || t('budget.newLine') })}
                      title={t('common.delete')}
                      onClick={() => edit({ lines: draft.lines.filter((_, i) => i !== index) })}
                    >
                      <Icon name="trash" size={18} />
                    </button>
                  </td>
                </tr>
              );
            })}
            {draft.lines.length === 0 && (
              <tr>
                <td colSpan={7 + draft.members.length + (spending ? 1 : 0)} className="muted center">
                  {t('budget.noLines')}
                </td>
              </tr>
            )}
          </tbody>
          <tfoot>
            <tr>
              <th>{t('budget.totalRow')}</th>
              <td />
              <td />
              <td className="number">{euros(results.total)}</td>
              <td />
              <td />
              {draft.members.map((member, i) => (
                <td key={member.userId} className="number">
                  {euros(results.members[i]?.share ?? 0)}
                </td>
              ))}
              {spending && (
                <td className="small">
                  {euros(spending.total)} / {euros(spending.planned)}
                  {spending.other > 0 && <span className="muted"> {t('budget.otherIncluded', { amount: euros(spending.other) })}</span>}
                </td>
              )}
              <td />
            </tr>
          </tfoot>
        </table>
      </div>
      <button type="button" className="button budget-add-line" onClick={addLine}>
        <Icon name="plus" size={18} /> {t('budget.addLine')}
      </button>
    </div>
  );
}

/** Every month with each member's transfer; a click opens it. */
function History({ months, current, onSelect }: { months: BudgetSummary[]; current: string; onSelect: (month: string) => void }) {
  const { t, locale } = useI18n();
  return (
    <>
      <h2 className="section-title">{t('budget.history')}</h2>
      <ul className="cards">
        {months.map((month) => (
          <li key={month.month} className={`card row-card${month.month === current ? ' budget-current' : ''}`}>
            <button type="button" className="row-main" aria-current={month.month === current ? 'true' : undefined} onClick={() => onSelect(month.month)}>
              <span className="row-text">
                <strong className="capitalize">{formatMonth(month.month, locale)}</strong>
                <span className="muted small">
                  {month.members.map((member) => `${member.displayName || t('common.someone')} ${formatEuros(member.transfer, locale)}`).join(' · ')}
                </span>
              </span>
              <span className="muted small">
                {formatEuros(month.total, locale)}
                {month.spent > 0 && ` · ${t('budget.spentInMonth', { amount: formatEuros(month.spent, locale) })}`}
              </span>
            </button>
          </li>
        ))}
      </ul>
    </>
  );
}
