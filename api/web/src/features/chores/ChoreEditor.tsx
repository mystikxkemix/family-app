import { useState } from 'react';
import { useI18n } from '../../i18n';
import { choresApi, type ChoreBody } from '../../lib/api';
import { useMe } from '../../lib/session';
import { moveId } from '../../lib/reorder';
import { choreUnits, type Chore, type ChoreEvery, type ChoreUnit } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Field, Modal, Segmented } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { parseDay, weekDays, mondayOf } from '../meals/week';
import { firstDue, isoWeekday } from './schedule';

const maxCount: Record<ChoreUnit, number> = { day: 365, week: 52, month: 24 };

/** Creates or edits a chore. `today` is the household's day. */
export function ChoreEditor({
  chore,
  today,
  onClose,
  onSaved,
}: {
  chore?: Chore;
  today: string;
  onClose: () => void;
  onSaved: () => Promise<void>;
}) {
  const { t, locale } = useI18n();
  const { run } = useFeedback();
  const me = useMe();
  const [name, setName] = useState(chore?.name ?? '');
  const [emoji, setEmoji] = useState(chore?.emoji ?? '');
  const [unit, setUnit] = useState<ChoreUnit>(chore?.every.unit ?? 'week');
  const [count, setCount] = useState(String(chore?.every.count ?? 1));
  const [weekday, setWeekday] = useState(chore?.every.weekday ?? isoWeekday(chore?.dueDate ?? today));
  const [monthDay, setMonthDay] = useState(chore?.every.monthDay ?? parseDay(chore?.dueDate ?? today).getDate());
  const [dueDate, setDueDate] = useState(chore?.dueDate ?? today);
  const [rotation, setRotation] = useState<string[]>(chore?.rotation ?? me.members.map((member) => member.id));
  const [busy, setBusy] = useState(false);

  const number = Number(count);
  const valid =
    name.trim() !== '' && Number.isInteger(number) && number >= 1 && number <= maxCount[unit] && dueDate !== '' && rotation.length > 0;

  const everyOf = (nextUnit: ChoreUnit, nextWeekday: number, nextMonthDay: number): ChoreEvery => ({
    unit: nextUnit,
    count: number,
    ...(nextUnit === 'week' ? { weekday: nextWeekday } : {}),
    ...(nextUnit === 'month' ? { monthDay: nextMonthDay } : {}),
  });

  /** A new day of the week or month moves the next date with it. */
  const setSchedule = (nextUnit: ChoreUnit, nextWeekday: number, nextMonthDay: number) => {
    setUnit(nextUnit);
    setWeekday(nextWeekday);
    setMonthDay(nextMonthDay);
    setDueDate(firstDue(everyOf(nextUnit, nextWeekday, nextMonthDay), today));
  };

  const nameOf = (id: string) => me.members.find((member) => member.id === id)?.displayName ?? t('tasks.formerMember');

  const save = async () => {
    setBusy(true);
    const body: ChoreBody = { name: name.trim(), emoji: emoji.trim(), every: everyOf(unit, weekday, monthDay), rotation, dueDate };
    const saved = await run(() => (chore ? choresApi.update(chore.id, changes(chore, body)) : choresApi.create(body)));
    setBusy(false);
    if (saved) {
      await onSaved();
      onClose();
    }
  };

  const weekdayName = new Intl.DateTimeFormat(locale, { weekday: 'long' });

  return (
    <Modal
      title={chore ? t('chores.edit') : t('chores.new')}
      onClose={onClose}
      onSubmit={() => void save()}
      canSubmit={valid}
      busy={busy}
    >
      <Field label={t('chores.name')}>
        <input value={name} onChange={(e) => setName(e.target.value)} maxLength={60} />
      </Field>
      <Field label={t('chores.emoji')}>
        <input value={emoji} onChange={(e) => setEmoji(e.target.value)} maxLength={8} placeholder="🧹" />
      </Field>
      <Segmented<ChoreUnit>
        label={t('chores.frequency')}
        value={unit}
        onChange={(next) => setSchedule(next, weekday, monthDay)}
        options={choreUnits.map((value) => ({ value, label: t(`chores.unit.${value}`) }))}
      />
      <Field label={t(`chores.every.${unit}`)}>
        <input type="number" inputMode="numeric" min={1} max={maxCount[unit]} value={count} onChange={(e) => setCount(e.target.value)} />
      </Field>
      {unit === 'week' && (
        <Field label={t('chores.weekday')}>
          <select value={weekday} onChange={(e) => setSchedule(unit, Number(e.target.value), monthDay)}>
            {weekDays(mondayOf(parseDay(today))).map((day, index) => (
              <option key={index} value={index + 1}>
                {weekdayName.format(day)}
              </option>
            ))}
          </select>
        </Field>
      )}
      {unit === 'month' && (
        <Field label={t('chores.monthDay')} hint={t('chores.monthDayHint')}>
          <select value={monthDay} onChange={(e) => setSchedule(unit, weekday, Number(e.target.value))}>
            {Array.from({ length: 31 }, (_, index) => (
              <option key={index} value={index + 1}>
                {index + 1}
              </option>
            ))}
          </select>
        </Field>
      )}
      <Field label={t('chores.nextDate')}>
        <input type="date" value={dueDate} onChange={(e) => setDueDate(e.target.value)} />
      </Field>

      <div className="rotation-field">
        <p className="rotation-title">{t('chores.rotation')}</p>
        <ol className="rotation">
          {rotation.map((id, index) => (
            <li key={id}>
              <span>{nameOf(id)}</span>
              <button
                type="button"
                className="icon-button chore-up"
                aria-label={t('chores.moveUp', { name: nameOf(id) })}
                disabled={index === 0}
                onClick={() => setRotation(moveId(rotation, id, rotation[index - 1]))}
              >
                ↑
              </button>
              <button
                type="button"
                className="icon-button"
                aria-label={t('chores.moveDown', { name: nameOf(id) })}
                disabled={index === rotation.length - 1}
                onClick={() => setRotation(moveId(rotation, id, rotation[index + 1]))}
              >
                ↓
              </button>
              <button
                type="button"
                className="icon-button danger"
                aria-label={t('chores.remove', { name: nameOf(id) })}
                onClick={() => setRotation(rotation.filter((other) => other !== id))}
              >
                <Icon name="trash" size={18} />
              </button>
            </li>
          ))}
        </ol>
        {rotation.length === 0 && <p className="muted small">{t('chores.rotationEmpty')}</p>}
        {me.members.some((member) => !rotation.includes(member.id)) && (
          <select
            aria-label={t('chores.addMember')}
            value=""
            onChange={(e) => e.target.value && setRotation([...rotation, e.target.value])}
          >
            <option value="">{t('chores.addMember')}</option>
            {me.members
              .filter((member) => !rotation.includes(member.id))
              .map((member) => (
                <option key={member.id} value={member.id}>
                  {member.displayName}
                </option>
              ))}
          </select>
        )}
      </div>
    </Modal>
  );
}

/**
 * Only the changed fields, so that saving a new name does not send back an old
 * date or turn order.
 */
function changes(chore: Chore, body: ChoreBody): Partial<ChoreBody> {
  const result: Partial<ChoreBody> = {};
  if (body.name !== chore.name) result.name = body.name;
  if (body.emoji !== chore.emoji) result.emoji = body.emoji;
  const { unit, count, weekday, monthDay } = chore.every;
  if (body.every.unit !== unit || body.every.count !== count || body.every.weekday !== weekday || body.every.monthDay !== monthDay) {
    result.every = body.every;
  }
  if (body.dueDate !== chore.dueDate) result.dueDate = body.dueDate;
  if (body.rotation.join() !== chore.rotation.join()) result.rotation = body.rotation;
  return result;
}
