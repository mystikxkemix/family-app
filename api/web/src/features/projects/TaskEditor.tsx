import { useState } from 'react';
import { useI18n } from '../../i18n';
import { api } from '../../lib/api';
import { useMe } from '../../lib/session';
import { formatDateTime } from '../../lib/format';
import { taskStatuses, type ProjectTask, type TaskStatus } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Field, Modal, Segmented } from '../../components/ui';
import { useMemberLook } from './Avatars';
import { knownStatus } from './status';

/**
 * Edits one task: title, status (with the reason when blocked), assignees and
 * note. Only the changed fields are sent, so two people editing different
 * fields at once do not overwrite each other.
 */
export function TaskEditor({
  task,
  initialStatus,
  onClose,
  onSaved,
}: {
  task: ProjectTask;
  /** Opens the editor on this status (for example "blocked" from the row menu). */
  initialStatus?: TaskStatus;
  onClose: () => void;
  onSaved: () => Promise<void>;
}) {
  const { t, locale } = useI18n();
  const { run } = useFeedback();
  const me = useMe();
  const look = useMemberLook();
  const [title, setTitle] = useState(task.title);
  const [status, setStatus] = useState<TaskStatus>(initialStatus ?? knownStatus(task));
  const [reason, setReason] = useState(task.blockedReason);
  const [assigneeIds, setAssigneeIds] = useState(task.assigneeIds);
  const [note, setNote] = useState(task.note);
  const [busy, setBusy] = useState(false);

  const reasonMissing = status === 'blocked' && reason.trim() === '';
  const canSave = title.trim() !== '' && !reasonMissing;

  // Members first, then the assignees who left the household (shown as former members).
  const memberIds = me.members.map((member) => member.id);
  const formerIds = task.assigneeIds.filter((id) => !memberIds.includes(id));

  const toggleAssignee = (id: string) =>
    setAssigneeIds((current) => (current.includes(id) ? current.filter((other) => other !== id) : [...current, id]));

  const save = async () => {
    const body: Record<string, unknown> = {};
    if (title.trim() !== task.title) body.title = title.trim();
    if (note.trim() !== task.note) body.note = note.trim();
    const sameAssignees = assigneeIds.length === task.assigneeIds.length && assigneeIds.every((id) => task.assigneeIds.includes(id));
    if (!sameAssignees) body.assigneeIds = assigneeIds;
    if (status !== task.status) body.status = status;
    if (status === 'blocked' && reason.trim() !== task.blockedReason) body.blockedReason = reason.trim();
    if (Object.keys(body).length === 0) {
      onClose();
      return;
    }
    setBusy(true);
    const saved = await run(() => api.patch(`projects/${task.projectId}/tasks/${task.id}`, body));
    setBusy(false);
    if (saved) {
      await onSaved();
      onClose();
    }
  };

  const remove = () => {
    if (!window.confirm(t('tasks.deleteConfirm', { name: task.title }))) return;
    void run(() => api.delete(`projects/${task.projectId}/tasks/${task.id}`)).then(async (ok) => {
      if (ok) {
        await onSaved();
        onClose();
      }
    });
  };

  const changedStatus = knownStatus(task);
  return (
    <Modal
      title={t('tasks.edit')}
      onClose={onClose}
      onSubmit={() => void save()}
      canSubmit={canSave}
      busy={busy}
      footer={
        <button type="button" className="button button-danger" onClick={remove}>
          {t('common.delete')}
        </button>
      }
    >
      <Field label={t('tasks.titleField')}>
        <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={200} data-testid="task-title" />
      </Field>
      <Field label={t('tasks.status')}>
        <Segmented
          value={status}
          label={t('tasks.status')}
          options={taskStatuses.map((value) => ({ value, label: t(`tasks.status.${value}`) }))}
          onChange={setStatus}
        />
      </Field>
      {status === 'blocked' && (
        <Field label={t('tasks.blockedBy')}>
          <input
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            maxLength={200}
            placeholder={t('tasks.blockedByPlaceholder')}
            aria-invalid={reasonMissing}
            data-testid="task-reason"
            autoFocus={initialStatus === 'blocked'}
          />
        </Field>
      )}
      <div className="field">
        <span className="field-label">{t('tasks.assignees')}</span>
        <div className="assignee-chips">
          {[...memberIds, ...formerIds].map((id) => {
            const member = look(id);
            const selected = assigneeIds.includes(id);
            return (
              <button
                key={id}
                type="button"
                className={`assignee-chip${selected ? ' selected' : ''}`}
                aria-pressed={selected}
                onClick={() => toggleAssignee(id)}
              >
                <span className="avatar" style={{ background: member.color }} aria-hidden="true">
                  {member.initials}
                </span>
                {member.name}
              </button>
            );
          })}
        </div>
      </div>
      <Field label={t('tasks.note')}>
        <textarea value={note} onChange={(e) => setNote(e.target.value)} rows={3} maxLength={500} placeholder={t('tasks.notePlaceholder')} />
      </Field>
      {task.statusChangedBy && task.statusChangedAt && (
        <p className="muted small">
          {t(`tasks.changed.${changedStatus}`, {
            name: look(task.statusChangedBy).name,
            when: formatDateTime(new Date(task.statusChangedAt), locale),
          })}
        </p>
      )}
    </Modal>
  );
}
