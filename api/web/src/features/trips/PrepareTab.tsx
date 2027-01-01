import { useState, type FormEvent } from 'react';
import { useI18n } from '../../i18n';
import { tripsApi } from '../../lib/api';
import { useLoader } from '../../lib/hooks';
import { useMe, useSession } from '../../lib/session';
import { copyText, mapsLink } from '../../lib/format';
import { taskSections, type TaskSection, type TripDetail, type TripTask } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Field, Modal, SwipeRow } from '../../components/ui';
import { CheckCircle, Icon } from '../../components/Icon';
import { daysBetween, dayLabel, today } from './dates';
import { modeEmoji, sectionEmoji, sightEmoji, stayEmoji } from './model';
import type { TripSend } from './useTrip';
import { TicketsSection } from './files';

/** Things to do before leaving, with who does them, and the bookings. */
export function PrepareTab({ detail, send }: { detail: TripDetail; send: TripSend }) {
  const { t } = useI18n();
  const { tasks } = detail;
  const [editing, setEditing] = useState<TripTask>();
  const [copying, setCopying] = useState(false);
  const done = tasks.filter((task) => task.checked).length;

  return (
    <>
      <TicketsSection detail={detail} send={send} />
      <div className="card form-card">
        <div className="trip-line">
          <strong>{t('trips.progress', { done, total: tasks.length })}</strong>
          <button type="button" className="button" onClick={() => setCopying(true)}>
            <Icon name="copy" size={18} /> {t('trips.copyFrom')}
          </button>
        </div>
        <div className="progress trip-progress" role="progressbar" aria-valuemin={0} aria-valuemax={tasks.length} aria-valuenow={done} aria-label={t('trips.tab.prepare')}>
          <span style={{ width: `${tasks.length === 0 ? 0 : (done / tasks.length) * 100}%` }} />
        </div>
      </div>
      {taskSections.map((section) => (
        <Section key={section} section={section} tasks={tasks.filter((task) => task.section === section)} send={send} onEdit={setEditing} />
      ))}
      <Bookings detail={detail} />
      {editing && <TaskSheet task={editing} send={send} onClose={() => setEditing(undefined)} />}
      {copying && <CopySheet tripId={detail.trip.id} send={send} onClose={() => setCopying(false)} />}
    </>
  );
}

function Section({ section, tasks, send, onEdit }: { section: TaskSection; tasks: TripTask[]; send: TripSend; onEdit: (task: TripTask) => void }) {
  const { t } = useI18n();
  const me = useMe();
  const { memberName } = useSession();
  const [text, setText] = useState('');

  const add = (event: FormEvent) => {
    event.preventDefault();
    const value = text.trim();
    if (!value) return;
    setText('');
    void send('POST', 'tasks', { section, text: value });
  };

  const update = (task: TripTask, change: Partial<TripTask>) =>
    void send('PATCH', `tasks/${task.id}`, change, (current) => ({
      ...current,
      tasks: current.tasks.map((other) => (other.id === task.id ? { ...other, ...change } : other)),
    }));

  const remove = (task: TripTask) =>
    void send('DELETE', `tasks/${task.id}`, undefined, (current) => ({ ...current, tasks: current.tasks.filter((other) => other.id !== task.id) }));

  return (
    <div>
      <h2 className="section-title">
        {sectionEmoji[section]} {t(`trips.section.${section}`)}
      </h2>
      <form className="add-row card" onSubmit={add}>
        <Icon name="plus" />
        <input value={text} onChange={(e) => setText(e.target.value)} placeholder={t(`trips.addTask.${section}`)} aria-label={t(`trips.addTask.${section}`)} maxLength={200} />
        <button type="submit" className="button button-primary" disabled={text.trim() === ''}>
          {t('common.add')}
        </button>
      </form>
      <ul className="cards">
        {tasks.map((task) => (
          <SwipeRow key={task.id} className={`item${task.checked ? ' checked' : ''}`} trailing={[{ label: t('common.delete'), icon: 'trash', tone: 'danger', onClick: () => remove(task) }]}>
            <button type="button" className="check task-check" aria-pressed={task.checked} aria-label={`${t('tasks.status.done')}: ${task.text}`} onClick={() => update(task, { checked: !task.checked })}>
              <CheckCircle checked={task.checked} />
            </button>
            <button type="button" className="row-main" onClick={() => onEdit(task)}>
              <span className="item-text">{task.text}</span>
            </button>
            <select
              className="compact-select keep-on-phone task-who"
              aria-label={`${t('trips.assignee')}: ${task.text}`}
              value={task.assigneeId}
              onChange={(e) => update(task, { assigneeId: e.target.value })}
            >
              <option value="">{t('trips.anyone')}</option>
              {task.assigneeId && !me.members.some((member) => member.id === task.assigneeId) && (
                <option value={task.assigneeId}>{memberName(task.assigneeId, t('common.someone'))}</option>
              )}
              {me.members.map((member) => (
                <option key={member.id} value={member.id}>
                  {member.displayName}
                </option>
              ))}
            </select>
            <div className="row-actions">
              <button type="button" className="icon-button danger" aria-label={`${t('common.delete')}: ${task.text}`} onClick={() => remove(task)}>
                <Icon name="trash" size={18} />
              </button>
            </div>
          </SwipeRow>
        ))}
      </ul>
    </div>
  );
}

function TaskSheet({ task, send, onClose }: { task: TripTask; send: TripSend; onClose: () => void }) {
  const { t } = useI18n();
  const [text, setText] = useState(task.text);
  const [section, setSection] = useState<TaskSection>(task.section);

  return (
    <Modal
      title={t('trips.editTask')}
      onClose={onClose}
      onSubmit={() => void send('PATCH', `tasks/${task.id}`, { text: text.trim(), section }).then((ok) => ok && onClose())}
      canSubmit={text.trim() !== ''}
      footer={
        <button type="button" className="button button-danger" onClick={() => void send('DELETE', `tasks/${task.id}`).then((ok) => ok && onClose())}>
          <Icon name="trash" size={18} /> {t('common.delete')}
        </button>
      }
    >
      <Field label={t('trips.task')}>
        <input value={text} onChange={(e) => setText(e.target.value)} maxLength={200} />
      </Field>
      <Field label={t('trips.sectionField')}>
        <select value={section} onChange={(e) => setSection(e.target.value as TaskSection)}>
          {taskSections.map((value) => (
            <option key={value} value={value}>
              {t(`trips.section.${value}`)}
            </option>
          ))}
        </select>
      </Field>
    </Modal>
  );
}

function CopySheet({ tripId, send, onClose }: { tripId: string; send: TripSend; onClose: () => void }) {
  const { t } = useI18n();
  const { showInfo } = useFeedback();
  const trips = useLoader(() => tripsApi.list());
  const [from, setFrom] = useState('');
  const [sections, setSections] = useState<TaskSection[]>(['luggage']);
  const [busy, setBusy] = useState(false);
  const others = (trips.data ?? []).filter((trip) => trip.id !== tripId);

  const copy = async () => {
    setBusy(true);
    const ok = await send('POST', 'tasks/copy', { fromTripId: from, sections });
    setBusy(false);
    if (ok) {
      showInfo(t('trips.copiedTasks'));
      onClose();
    }
  };

  return (
    <Modal title={t('trips.copyFrom')} onClose={onClose} onSubmit={() => void copy()} submitLabel={t('common.copy')} canSubmit={from !== '' && sections.length > 0} busy={busy}>
      <Field label={t('trips.oneTrip')}>
        <select value={from} onChange={(e) => setFrom(e.target.value)}>
          <option value="">{t('trips.chooseTrip')}</option>
          {others.map((trip) => (
            <option key={trip.id} value={trip.id}>
              {trip.emoji} {trip.name}
            </option>
          ))}
        </select>
      </Field>
      {taskSections.map((section) => (
        <label key={section} className="toggle">
          <input type="checkbox" checked={sections.includes(section)} onChange={(e) => setSections(e.target.checked ? [...sections, section] : sections.filter((value) => value !== section))} />
          {t(`trips.section.${section}`)}
        </label>
      ))}
    </Modal>
  );
}

/** Booked journeys, stays and sights: reference, address, phone, cancellation. */
function Bookings({ detail }: { detail: TripDetail }) {
  const { t, locale } = useI18n();
  const { showInfo } = useFeedback();
  const now = today();
  const bookings = [
    ...detail.options
      .filter((option) => option.status === 'booked')
      .map((option) => ({
        id: option.id,
        emoji: option.kind === 'stay' ? stayEmoji : option.mode ? modeEmoji[option.mode] : '🧭',
        name: option.name,
        reference: option.reference,
        address: option.address,
        phone: option.phone,
        cancelBy: option.cancelBy,
      })),
    ...detail.sights
      .filter((sight) => sight.needsBooking && sight.booked)
      .map((sight) => ({
        id: sight.id,
        emoji: sightEmoji[sight.category],
        name: sight.name,
        reference: sight.reference,
        address: sight.address,
        phone: '',
        cancelBy: '',
      })),
  ];
  if (bookings.length === 0) return null;

  const copy = (value: string) => void copyText(value).then((ok) => ok && showInfo(t('common.copied')));

  return (
    <div>
      <h2 className="section-title">{t('trips.bookings')}</h2>
      <ul className="cards">
        {bookings.map((booking) => {
          const left = booking.cancelBy ? daysBetween(now, booking.cancelBy) : undefined;
          return (
            <li key={booking.id} className="card">
              <div className="row-card trip-row booking-row">
                <span className="emoji" aria-hidden="true">
                  {booking.emoji}
                </span>
                <span className="row-text grow-text">
                  <strong>{booking.name}</strong>
                  {booking.reference && (
                    <span className="small">
                      {t('trips.reference')} <code>{booking.reference}</code>
                    </span>
                  )}
                  {booking.address && (
                    <a className="small" href={mapsLink(booking.name, booking.address)} target="_blank" rel="noreferrer">
                      {booking.address}
                    </a>
                  )}
                  {booking.phone && (
                    <a className="small" href={`tel:${booking.phone.replace(/[^+\d]/g, '')}`}>
                      {booking.phone}
                    </a>
                  )}
                  {left !== undefined && (
                    <span className={`small ${left >= 0 && left <= 7 ? 'cancel-soon' : 'muted'}`}>
                      {t(left >= 0 ? 'trips.freeCancelUntil' : 'trips.freeCancelOver', { date: dayLabel(booking.cancelBy, locale) })}
                    </span>
                  )}
                </span>
                {booking.reference && (
                  <button type="button" className="icon-button keep-on-phone" aria-label={`${t('common.copy')}: ${booking.reference}`} title={t('common.copy')} onClick={() => copy(booking.reference)}>
                    <Icon name="copy" size={18} />
                  </button>
                )}
              </div>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
