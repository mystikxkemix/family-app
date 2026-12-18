import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useI18n } from '../../i18n';
import { api } from '../../lib/api';
import { navigate, useLoader } from '../../lib/hooks';
import { taskStatuses, type Project, type ProjectTask, type TaskStatus } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { IconButton, Loading, PageHeader } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { ProjectEditor, projectTitle } from './ProjectsPage';
import { Avatars } from './Avatars';
import { TaskEditor } from './TaskEditor';
import { knownStatus } from './status';

/** Above this many done tasks, the Done section starts folded. */
const foldDoneAfter = 10;

/** The tasks of one project in three sections: Blocked, To do, Done. */
export function ProjectDetailPage({ projectId }: { projectId: string }) {
  const { t } = useI18n();
  const { run } = useFeedback();
  const project = useLoader(
    () => api.get<Project[]>('projects').then((all) => all.find((item) => item.id === projectId) ?? null),
    [projectId],
  );
  const tasks = useLoader(() => api.get<ProjectTask[]>(`projects/${projectId}/tasks`), [projectId]);
  const [newTitle, setNewTitle] = useState('');
  const [editing, setEditing] = useState<{ task: ProjectTask; status?: TaskStatus }>();
  const [renaming, setRenaming] = useState(false);
  const [showDone, setShowDone] = useState(false);
  const addField = useRef<HTMLInputElement>(null);

  const all = tasks.data ?? [];
  const blocked = all.filter((task) => knownStatus(task) === 'blocked');
  const todo = all.filter((task) => knownStatus(task) === 'todo');
  const done = all
    .filter((task) => knownStatus(task) === 'done')
    .sort((a, b) => (b.statusChangedAt ?? '').localeCompare(a.statusChangedAt ?? ''));
  const doneFolded = done.length > foldDoneAfter && !showDone;

  /** Adds the task and keeps the focus in the field for the next one. */
  const add = (event: FormEvent) => {
    event.preventDefault();
    const title = newTitle.trim();
    if (!title) return;
    setNewTitle('');
    addField.current?.focus();
    void run(async () => {
      const task = await api.post<ProjectTask>(`projects/${projectId}/tasks`, { title });
      tasks.setData((current) => [...(current ?? []), task]);
    });
  };

  /** Moves a task to To do or Done at once, then saves. Blocked needs a reason: it opens the editor. */
  const setStatus = (task: ProjectTask, status: TaskStatus) => {
    if (status === knownStatus(task)) return;
    if (status === 'blocked') {
      setEditing({ task, status });
      return;
    }
    tasks.setData((current) =>
      current?.map((other) =>
        other.id === task.id ? { ...other, status, blockedReason: '', statusChangedAt: new Date().toISOString() } : other,
      ),
    );
    void run(async () => {
      const updated = await api.patch<ProjectTask>(`projects/${projectId}/tasks/${task.id}`, { status });
      tasks.setData((current) => current?.map((other) => (other.id === updated.id ? updated : other)));
    }).then((ok) => {
      if (!ok) void tasks.reload();
    });
  };

  const removeProject = () => {
    if (!project.data || !window.confirm(t('projects.deleteConfirm', { name: project.data.name }))) return;
    void run(() => api.delete(`projects/${projectId}`)).then((ok) => {
      if (ok) navigate('/projects');
    });
  };

  // The project was deleted (here or by someone else): back to all projects.
  useEffect(() => {
    if (project.data === null) navigate('/projects');
  }, [project.data]);

  const rowProps = { onStatus: setStatus, onEdit: (task: ProjectTask) => setEditing({ task }) };
  return (
    <section className="page">
      <PageHeader
        title={project.data ? projectTitle(project.data) : ''}
        onBack={() => navigate('/projects')}
        backLabel={t('projects.title')}
        actions={
          <>
            <IconButton icon="edit" label={t('projects.renameShort')} onClick={() => setRenaming(true)} compact />
            <IconButton icon="trash" label={t('common.delete')} onClick={removeProject} compact />
          </>
        }
      />
      <form className="add-row card" onSubmit={add}>
        <Icon name="plus" />
        <input
          ref={addField}
          value={newTitle}
          onChange={(e) => setNewTitle(e.target.value)}
          placeholder={t('tasks.add')}
          aria-label={t('tasks.add')}
          maxLength={200}
          data-testid="task-add"
        />
        <button type="submit" className="button button-primary" disabled={newTitle.trim() === ''}>
          {t('common.add')}
        </button>
      </form>
      {tasks.loading && <Loading />}
      {tasks.data && all.length === 0 && <p className="muted center">{t('tasks.empty')}</p>}
      {blocked.length > 0 && (
        <>
          <h2 className="section-title">{t('tasks.sectionBlocked', { count: blocked.length })}</h2>
          <TaskGroup tasks={blocked} {...rowProps} />
        </>
      )}
      {todo.length > 0 && (
        <>
          <h2 className="section-title">{t('tasks.sectionTodo', { count: todo.length })}</h2>
          <TaskGroup tasks={todo} {...rowProps} />
        </>
      )}
      {done.length > 0 && (
        <>
          <h2 className="section-title">{t('tasks.sectionDone', { count: done.length })}</h2>
          {!doneFolded && <TaskGroup tasks={done} {...rowProps} />}
          {done.length > foldDoneAfter && (
            <button type="button" className="button fold-button" onClick={() => setShowDone(!showDone)}>
              {doneFolded ? t('tasks.showDone', { count: done.length }) : t('tasks.hideDone')}
            </button>
          )}
        </>
      )}
      {editing && (
        <TaskEditor
          task={editing.task}
          initialStatus={editing.status}
          onClose={() => setEditing(undefined)}
          onSaved={tasks.reload}
        />
      )}
      {renaming && project.data && (
        <ProjectEditor project={project.data} onClose={() => setRenaming(false)} onSaved={project.reload} />
      )}
    </section>
  );
}

function TaskGroup({
  tasks,
  onStatus,
  onEdit,
}: {
  tasks: ProjectTask[];
  onStatus: (task: ProjectTask, status: TaskStatus) => void;
  onEdit: (task: ProjectTask) => void;
}) {
  const { t } = useI18n();
  return (
    <ul className="card task-rows">
      {tasks.map((task) => {
        const status = knownStatus(task);
        return (
          <li key={task.id} className={`task-row ${status}`} data-testid={`task-${task.id}`}>
            <button
              type="button"
              className={`task-status ${status}`}
              aria-label={status === 'done' ? t('tasks.markTodo') : status === 'todo' ? t('tasks.markDone') : t('tasks.edit')}
              title={status === 'done' ? t('tasks.markTodo') : status === 'todo' ? t('tasks.markDone') : t('tasks.edit')}
              onClick={() => (status === 'blocked' ? onEdit(task) : onStatus(task, status === 'done' ? 'todo' : 'done'))}
            >
              {status === 'done' && <Icon name="check" size={14} />}
              {status === 'blocked' && <span aria-hidden="true">!</span>}
            </button>
            <button type="button" className="task-main" onClick={() => onEdit(task)}>
              <span className="task-title">{task.title}</span>
              {status === 'blocked' && task.blockedReason && (
                <span className="task-reason">{t('tasks.blockedLine', { reason: task.blockedReason })}</span>
              )}
              {task.assigneeIds.length === 0 && status !== 'done' && <span className="muted small">{t('tasks.nobody')}</span>}
            </button>
            <Avatars userIds={task.assigneeIds} />
            <select
              className="task-select"
              value={status}
              aria-label={t('tasks.status')}
              onChange={(event) => onStatus(task, event.target.value as TaskStatus)}
            >
              {taskStatuses.map((value) => (
                <option key={value} value={value}>
                  {t(`tasks.status.${value}`)}
                </option>
              ))}
            </select>
          </li>
        );
      })}
    </ul>
  );
}
