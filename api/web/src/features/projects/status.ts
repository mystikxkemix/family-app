import { taskStatuses, type ProjectTask, type TaskStatus } from '../../lib/types';

/** A status this website does not know yet is shown as "to do". */
export function knownStatus(task: ProjectTask): TaskStatus {
  return taskStatuses.includes(task.status) ? task.status : 'todo';
}
