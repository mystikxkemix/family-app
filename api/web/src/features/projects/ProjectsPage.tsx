import { useState } from 'react';
import { useI18n } from '../../i18n';
import { api } from '../../lib/api';
import { navigate, useLoader } from '../../lib/hooks';
import type { Project } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { EmptyState, Field, IconButton, Loading, Modal, PageHeader } from '../../components/ui';

export const defaultProjectEmoji = '🗂️';

export function projectTitle(project: Project): string {
  return `${project.emoji || defaultProjectEmoji} ${project.name}`;
}

/** All projects of the household, newest activity first, with their task counts. */
export function ProjectsPage() {
  const { t, tp } = useI18n();
  const projects = useLoader(() => api.get<Project[]>('projects'));
  const [creating, setCreating] = useState(false);

  return (
    <section className="page">
      <PageHeader
        title={t('projects.title')}
        actions={<IconButton icon="plus" label={t('projects.new')} kind="primary" onClick={() => setCreating(true)} />}
      />
      {projects.loading && <Loading />}
      {projects.data && projects.data.length === 0 && (
        <EmptyState icon="projects" title={t('projects.emptyTitle')} body={t('projects.emptyBody')} />
      )}
      <ul className="project-grid">
        {projects.data?.map((project) => {
          const total = project.todoCount + project.blockedCount + project.doneCount;
          return (
            <li key={project.id}>
              <button
                type="button"
                className="card project-card"
                data-testid={`project-${project.id}`}
                onClick={() => navigate(`/projects/${project.id}`)}
              >
                <span className="project-emoji" aria-hidden="true">
                  {project.emoji || defaultProjectEmoji}
                </span>
                <span className="row-text">
                  <strong>{project.name}</strong>
                  <span className="badges">
                    {total === 0 && <span className="badge">{t('projects.noTasks')}</span>}
                    {project.todoCount > 0 && <span className="badge">{tp('projects.todo', project.todoCount)}</span>}
                    {project.blockedCount > 0 && (
                      <span className="badge warning">{tp('projects.blocked', project.blockedCount)}</span>
                    )}
                    {project.doneCount > 0 && <span className="badge success">{tp('projects.done', project.doneCount)}</span>}
                  </span>
                </span>
              </button>
            </li>
          );
        })}
      </ul>
      {creating && <ProjectEditor onClose={() => setCreating(false)} onSaved={(project) => navigate(`/projects/${project.id}`)} />}
    </section>
  );
}

/** Creates a project, or renames one when `project` is given. */
export function ProjectEditor({
  project,
  onClose,
  onSaved,
}: {
  project?: Project;
  onClose: () => void;
  onSaved: (project: Project) => void | Promise<void>;
}) {
  const { t } = useI18n();
  const { run } = useFeedback();
  const [name, setName] = useState(project?.name ?? '');
  const [emoji, setEmoji] = useState(project?.emoji ?? '');
  const [busy, setBusy] = useState(false);

  const save = async () => {
    setBusy(true);
    const body = { name: name.trim(), emoji: emoji.trim() };
    let saved: Project | undefined;
    const ok = await run(async () => {
      saved = await (project ? api.patch<Project>(`projects/${project.id}`, body) : api.post<Project>('projects', body));
    });
    setBusy(false);
    if (ok && saved) {
      onClose();
      await onSaved(saved);
    }
  };

  return (
    <Modal
      title={project ? t('projects.rename') : t('projects.new')}
      onClose={onClose}
      onSubmit={() => void save()}
      canSubmit={name.trim() !== ''}
      busy={busy}
    >
      <Field label={t('projects.name')}>
        <input value={name} onChange={(e) => setName(e.target.value)} maxLength={60} data-testid="project-name" />
      </Field>
      <Field label={t('projects.emoji')}>
        <input value={emoji} onChange={(e) => setEmoji(e.target.value)} maxLength={8} placeholder={defaultProjectEmoji} />
      </Field>
    </Modal>
  );
}
