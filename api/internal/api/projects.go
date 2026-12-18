package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"familyapp/internal/push"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Limits of the projects feature (issue #22).
const (
	maxProjectsPerHousehold = 100
	maxTasksPerProject      = 500
)

// --- Projects -----------------------------------------------------------------

type projectRequest struct {
	Name  *string `json:"name"`
	Emoji *string `json:"emoji"`
}

// fields validates the request and returns the fields it sets.
func (request projectRequest) fields(creating bool) (bson.M, error) {
	set := bson.M{}
	if request.Name != nil || creating {
		name, err := cleanText("name", deref(request.Name), true, 60)
		if err != nil {
			return nil, err
		}
		set["name"] = name
	}
	if request.Emoji != nil || creating {
		emoji, err := cleanText("emoji", deref(request.Emoji), false, 8)
		if err != nil {
			return nil, err
		}
		set["emoji"] = emoji
	}
	if len(set) == 0 {
		return nil, badRequest("nothing to change")
	}
	return set, nil
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request, caller principal) error {
	projects, err := s.store.Projects(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, projects)
	return nil
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request projectRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(true)
	if err != nil {
		return err
	}
	count, err := s.store.CountProjects(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	if count >= maxProjectsPerHousehold {
		return badRequest("a household can have at most %d projects", maxProjectsPerHousehold)
	}
	project := &store.Project{
		HouseholdID: caller.HouseholdID,
		Name:        fields["name"].(string),
		Emoji:       fields["emoji"].(string),
		CreatedBy:   caller.User.ID,
	}
	if err := s.store.CreateProject(r.Context(), project); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, project)
	return nil
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request, caller principal) error {
	projectID, err := pathID(r, "projectId")
	if err != nil {
		return err
	}
	var request projectRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(false)
	if err != nil {
		return err
	}
	project, err := s.store.UpdateProject(r.Context(), caller.HouseholdID, projectID, fields)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, project)
	return nil
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request, caller principal) error {
	projectID, err := pathID(r, "projectId")
	if err != nil {
		return err
	}
	if err := s.store.DeleteProject(r.Context(), caller.HouseholdID, projectID); err != nil {
		return err
	}
	noContent(w)
	return nil
}

// --- Tasks --------------------------------------------------------------------

type taskRequest struct {
	Title         *string   `json:"title"`
	Note          *string   `json:"note"`
	AssigneeIDs   *[]string `json:"assigneeIds"`
	Status        *string   `json:"status"`
	BlockedReason *string   `json:"blockedReason"`
}

// requireProject loads the project of the path, checking it is in the household.
func (s *Server) requireProject(r *http.Request, caller principal) (*store.Project, error) {
	projectID, err := pathID(r, "projectId")
	if err != nil {
		return nil, err
	}
	return s.store.ProjectByID(r.Context(), caller.HouseholdID, projectID)
}

// assignees checks that every id is a member of the household and removes
// duplicates. The order of the request is kept.
func (s *Server) assignees(ctx context.Context, householdID bson.ObjectID, ids []string) ([]bson.ObjectID, error) {
	result := []bson.ObjectID{}
	if len(ids) == 0 {
		return result, nil
	}
	members, err := s.store.HouseholdMembers(ctx, householdID)
	if err != nil {
		return nil, err
	}
	isMember := make(map[bson.ObjectID]bool, len(members))
	for _, member := range members {
		isMember[member.ID] = true
	}
	seen := make(map[bson.ObjectID]bool, len(ids))
	for _, hex := range ids {
		id, err := bson.ObjectIDFromHex(hex)
		if err != nil || !isMember[id] {
			return nil, badRequest("assigneeIds must only hold members of the household")
		}
		if !seen[id] {
			seen[id] = true
			result = append(result, id)
		}
	}
	return result, nil
}

// taskStatus applies the status rules: "blocked" needs a reason (sent now or
// already on the task); any other status has no reason. It returns the status
// and the reason the task will have.
func taskStatus(request taskRequest, currentStatus, currentReason string) (string, string, error) {
	status := currentStatus
	if request.Status != nil {
		status = *request.Status
		if err := oneOf("status", status, store.TaskStatusTodo, store.TaskStatusBlocked, store.TaskStatusDone); err != nil {
			return "", "", err
		}
	}
	reason := ""
	if request.BlockedReason != nil {
		var err error
		if reason, err = cleanText("blockedReason", *request.BlockedReason, false, 200); err != nil {
			return "", "", err
		}
	}
	if status != store.TaskStatusBlocked {
		if reason != "" {
			return "", "", badRequest("blockedReason is only for a blocked task")
		}
		return status, "", nil
	}
	if request.BlockedReason == nil {
		reason = currentReason
	}
	if reason == "" {
		return "", "", badRequest("blockedReason is required for a blocked task")
	}
	return status, reason, nil
}

func (s *Server) listProjectTasks(w http.ResponseWriter, r *http.Request, caller principal) error {
	project, err := s.requireProject(r, caller)
	if err != nil {
		return err
	}
	tasks, err := s.store.ProjectTasks(r.Context(), caller.HouseholdID, project.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, tasks)
	return nil
}

func (s *Server) createProjectTask(w http.ResponseWriter, r *http.Request, caller principal) error {
	project, err := s.requireProject(r, caller)
	if err != nil {
		return err
	}
	var request taskRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	title, err := cleanText("title", deref(request.Title), true, 200)
	if err != nil {
		return err
	}
	note, err := cleanText("note", deref(request.Note), false, 500)
	if err != nil {
		return err
	}
	status, reason, err := taskStatus(request, store.TaskStatusTodo, "")
	if err != nil {
		return err
	}
	assigneeIDs, err := s.assignees(r.Context(), caller.HouseholdID, deref(request.AssigneeIDs))
	if err != nil {
		return err
	}
	count, err := s.store.CountProjectTasks(r.Context(), caller.HouseholdID, project.ID)
	if err != nil {
		return err
	}
	if count >= maxTasksPerProject {
		return badRequest("a project can have at most %d tasks", maxTasksPerProject)
	}
	task := &store.ProjectTask{
		HouseholdID:   caller.HouseholdID,
		ProjectID:     project.ID,
		Title:         title,
		Note:          note,
		AssigneeIDs:   assigneeIDs,
		Status:        status,
		BlockedReason: reason,
		CreatedBy:     caller.User.ID,
	}
	// A task created as blocked or done already has a status change to show.
	if status != store.TaskStatusTodo {
		now := store.Now()
		task.StatusChangedBy = &caller.User.ID
		task.StatusChangedAt = &now
	}
	if err := s.store.CreateProjectTask(r.Context(), task); err != nil {
		return err
	}
	s.notifyTaskAssigned(r.Context(), caller, project, task, newAssignees(nil, task.AssigneeIDs, caller.User.ID))
	writeJSON(w, http.StatusCreated, task)
	return nil
}

func (s *Server) updateProjectTask(w http.ResponseWriter, r *http.Request, caller principal) error {
	project, err := s.requireProject(r, caller)
	if err != nil {
		return err
	}
	taskID, err := pathID(r, "taskId")
	if err != nil {
		return err
	}
	var request taskRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	current, err := s.store.ProjectTaskByID(r.Context(), caller.HouseholdID, project.ID, taskID)
	if err != nil {
		return err
	}

	set := bson.M{}
	if request.Title != nil {
		if set["title"], err = cleanText("title", *request.Title, true, 200); err != nil {
			return err
		}
	}
	if request.Note != nil {
		if set["note"], err = cleanText("note", *request.Note, false, 500); err != nil {
			return err
		}
	}
	if request.AssigneeIDs != nil {
		if set["assigneeIds"], err = s.assignees(r.Context(), caller.HouseholdID, *request.AssigneeIDs); err != nil {
			return err
		}
	}
	if request.Status != nil || request.BlockedReason != nil {
		status, reason, err := taskStatus(request, current.Status, current.BlockedReason)
		if err != nil {
			return err
		}
		set["status"] = status
		set["blockedReason"] = reason
		if status != current.Status {
			set["statusChangedBy"] = caller.User.ID
			set["statusChangedAt"] = store.Now()
		}
	}
	if len(set) == 0 {
		return badRequest("nothing to change")
	}
	task, err := s.store.UpdateProjectTask(r.Context(), caller.HouseholdID, project.ID, taskID, bson.M{"$set": set})
	if err != nil {
		return err
	}
	s.notifyTaskAssigned(r.Context(), caller, project, task, newAssignees(current.AssigneeIDs, task.AssigneeIDs, caller.User.ID))
	writeJSON(w, http.StatusOK, task)
	return nil
}

// newAssignees returns who is in after but not in before, without the actor
// (nobody needs a push for assigning themselves).
func newAssignees(before, after []bson.ObjectID, actor bson.ObjectID) []bson.ObjectID {
	already := make(map[bson.ObjectID]bool, len(before)+1)
	already[actor] = true
	for _, id := range before {
		already[id] = true
	}
	var added []bson.ObjectID
	for _, id := range after {
		if !already[id] {
			already[id] = true
			added = append(added, id)
		}
	}
	return added
}

// notifyTaskAssigned pushes "assigned you a task" to the new assignees who
// keep the setting on. A burst of tasks (same person, same actor, same
// project) becomes one push. A task that is already done sends nothing.
func (s *Server) notifyTaskAssigned(ctx context.Context, caller principal, project *store.Project, task *store.ProjectTask, recipients []bson.ObjectID) {
	if len(recipients) == 0 || task.Status == store.TaskStatusDone {
		return
	}
	members, err := s.store.HouseholdMembers(ctx, caller.HouseholdID)
	if err != nil {
		s.log.Warn("load members for task push", "error", err)
		return
	}
	pushOff := make(map[bson.ObjectID]bool, len(members))
	for _, member := range members {
		pushOff[member.ID] = member.TaskPushOff
	}
	actor, title, taskID, projectID := caller.User.DisplayName, task.Title, task.ID.Hex(), project.ID.Hex()
	header := project.Name
	if project.Emoji != "" {
		header = project.Emoji + " " + project.Name
	}
	for _, recipient := range recipients {
		if off, isMember := pushOff[recipient]; off || !isMember {
			continue
		}
		key := "task-assigned:" + recipient.Hex() + ":" + caller.User.ID.Hex() + ":" + projectID
		s.notifier.NotifyUsersBatched(key, caller.HouseholdID, []bson.ObjectID{recipient}, func(count int) push.Notification {
			notification := push.Notification{
				Title:       header,
				Body:        fmt.Sprintf("%s assigned you \"%s\"", actor, title),
				BodyLocKey:  "push.task.assigned.one",
				BodyLocArgs: []string{actor, title},
				ThreadID:    "project-" + projectID,
				Data:        map[string]string{"kind": "task", "projectId": projectID, "taskId": taskID},
			}
			if count > 1 {
				notification.Body = fmt.Sprintf("%s assigned you %d tasks", actor, count)
				notification.BodyLocKey = "push.task.assigned.many"
				notification.BodyLocArgs = []string{actor, strconv.Itoa(count)}
				notification.Data = map[string]string{"kind": "project", "projectId": projectID}
			}
			return notification
		})
	}
}

func (s *Server) deleteProjectTask(w http.ResponseWriter, r *http.Request, caller principal) error {
	project, err := s.requireProject(r, caller)
	if err != nil {
		return err
	}
	taskID, err := pathID(r, "taskId")
	if err != nil {
		return err
	}
	if err := s.store.DeleteProjectTask(r.Context(), caller.HouseholdID, project.ID, taskID); err != nil {
		return err
	}
	noContent(w)
	return nil
}
