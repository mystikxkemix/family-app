package api

import (
	"context"
	"strings"
	"testing"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestProjects(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	var invite inviteResponse
	alex.call("POST", "/api/v1/household/invites", nil, 201, &invite)
	var samAuth authResponse
	(&client{t: t, base: httpServer.URL}).call("POST", "/api/v1/auth/register", map[string]string{"username": "sam", "password": "password-2", "displayName": "Sam", "inviteCode": invite.Code}, 201, &samAuth)
	sam := &client{t: t, base: httpServer.URL, token: samAuth.Token}
	var me meResponse
	alex.call("GET", "/api/v1/me", nil, 200, &me)
	alexID, samID := me.User.ID.Hex(), samAuth.User.ID.Hex()

	// --- Projects. ---
	var trip, repair store.Project
	alex.call("POST", "/api/v1/projects", map[string]string{"name": "  Summer trip ", "emoji": "🏖️"}, 201, &trip)
	if trip.Name != "Summer trip" || trip.Emoji != "🏖️" || trip.CreatedBy != me.User.ID {
		t.Fatalf("created project: %+v", trip)
	}
	alex.call("POST", "/api/v1/projects", map[string]string{"name": " "}, 400, nil)
	alex.call("POST", "/api/v1/projects", map[string]string{"name": strings.Repeat("x", 61)}, 400, nil)
	alex.call("POST", "/api/v1/projects", map[string]string{"name": "x", "emoji": strings.Repeat("x", 9)}, 400, nil)
	sam.call("POST", "/api/v1/projects", map[string]string{"name": "Bathroom repair"}, 201, &repair)
	var renamed store.Project
	sam.call("PATCH", "/api/v1/projects/"+repair.ID.Hex(), map[string]string{"name": "Bathroom", "emoji": "🛠️"}, 200, &renamed)
	if renamed.Name != "Bathroom" || renamed.Emoji != "🛠️" {
		t.Fatalf("renamed project: %+v", renamed)
	}
	sam.call("PATCH", "/api/v1/projects/"+repair.ID.Hex(), map[string]string{}, 400, nil)

	// --- Tasks: create, with assignees. ---
	tasksPath := "/api/v1/projects/" + trip.ID.Hex() + "/tasks"
	var tickets, hotel, car store.ProjectTask
	alex.call("POST", tasksPath, map[string]any{"title": "Book the tickets", "assigneeIds": []string{alexID, samID, alexID}}, 201, &tickets)
	if tickets.Status != store.TaskStatusTodo || len(tickets.AssigneeIDs) != 2 || tickets.StatusChangedBy != nil {
		t.Fatalf("new task: %+v", tickets)
	}
	alex.call("POST", tasksPath, map[string]any{"title": "Book the hotel"}, 201, &hotel)
	if hotel.AssigneeIDs == nil || len(hotel.AssigneeIDs) != 0 {
		t.Fatalf("a task with nobody assigned must have an empty list: %+v", hotel)
	}
	alex.call("POST", tasksPath, map[string]any{"title": "Rent a car", "status": "blocked", "blockedReason": "waiting for the dates"}, 201, &car)
	if car.Status != store.TaskStatusBlocked || car.BlockedReason != "waiting for the dates" || car.StatusChangedBy == nil {
		t.Fatalf("blocked task: %+v", car)
	}

	// --- Validation. ---
	stranger := strangerClient(t, server, httpServer.URL)
	var strangerMe meResponse
	stranger.call("GET", "/api/v1/me", nil, 200, &strangerMe)
	alex.call("POST", tasksPath, map[string]any{"title": "x", "assigneeIds": []string{strangerMe.User.ID.Hex()}}, 400, nil)
	alex.call("POST", tasksPath, map[string]any{"title": "x", "assigneeIds": []string{"nope"}}, 400, nil)
	alex.call("POST", tasksPath, map[string]any{"title": "x", "assigneeIds": []string{bson.NewObjectID().Hex()}}, 400, nil)
	alex.call("POST", tasksPath, map[string]any{"title": "x", "status": "blocked"}, 400, nil)
	alex.call("POST", tasksPath, map[string]any{"title": "x", "status": "blocked", "blockedReason": "  "}, 400, nil)
	alex.call("POST", tasksPath, map[string]any{"title": "x", "status": "blocked", "blockedReason": strings.Repeat("x", 201)}, 400, nil)
	alex.call("POST", tasksPath, map[string]any{"title": "x", "status": "later"}, 400, nil)
	alex.call("POST", tasksPath, map[string]any{"title": "x", "blockedReason": "why"}, 400, nil)
	alex.call("POST", tasksPath, map[string]any{"title": " "}, 400, nil)
	alex.call("POST", tasksPath, map[string]any{"title": strings.Repeat("x", 201)}, 400, nil)
	alex.call("POST", tasksPath, map[string]any{"title": "x", "note": strings.Repeat("x", 501)}, 400, nil)

	// --- Status changes. ---
	ticketsPath := tasksPath + "/" + tickets.ID.Hex()
	var updated store.ProjectTask
	alex.call("PATCH", ticketsPath, map[string]any{"title": "Book the train"}, 200, &updated)
	if updated.Title != "Book the train" || updated.StatusChangedBy != nil {
		t.Fatalf("a title change is not a status change: %+v", updated)
	}
	alex.call("PATCH", ticketsPath, map[string]any{"status": "blocked"}, 400, nil)
	alex.call("PATCH", ticketsPath, map[string]any{"blockedReason": "why"}, 400, nil)
	sam.call("PATCH", ticketsPath, map[string]any{"status": "blocked", "blockedReason": "waiting for the prices"}, 200, &updated)
	if updated.Status != "blocked" || updated.BlockedReason != "waiting for the prices" ||
		updated.StatusChangedBy == nil || *updated.StatusChangedBy != samAuth.User.ID || updated.StatusChangedAt == nil {
		t.Fatalf("blocked: %+v", updated)
	}
	// The reason can change while the task stays blocked; it cannot be emptied.
	alex.call("PATCH", ticketsPath, map[string]any{"blockedReason": "waiting for Sam"}, 200, &updated)
	if updated.BlockedReason != "waiting for Sam" || *updated.StatusChangedBy != samAuth.User.ID {
		t.Fatalf("new reason: %+v", updated)
	}
	alex.call("PATCH", ticketsPath, map[string]any{"blockedReason": ""}, 400, nil)
	alex.call("PATCH", ticketsPath, map[string]any{"status": "done"}, 200, &updated)
	if updated.Status != "done" || updated.BlockedReason != "" || *updated.StatusChangedBy != me.User.ID {
		t.Fatalf("done must clear the reason: %+v", updated)
	}
	alex.call("PATCH", ticketsPath, map[string]any{"status": "done", "blockedReason": "x"}, 400, nil)
	alex.call("PATCH", ticketsPath, map[string]any{"assigneeIds": []string{}}, 200, &updated)
	if len(updated.AssigneeIDs) != 0 || updated.Status != "done" {
		t.Fatalf("clear assignees: %+v", updated)
	}
	alex.call("PATCH", ticketsPath, map[string]any{}, 400, nil)
	alex.call("PATCH", ticketsPath, map[string]any{"unknown": 1}, 400, nil)
	alex.call("PATCH", tasksPath+"/"+bson.NewObjectID().Hex(), map[string]any{"title": "x"}, 404, nil)
	alex.call("PATCH", "/api/v1/projects/"+repair.ID.Hex()+"/tasks/"+tickets.ID.Hex(), map[string]any{"title": "x"}, 404, nil)

	// --- Counts and order: the trip has the newest activity. ---
	var projects []store.Project
	sam.call("GET", "/api/v1/projects", nil, 200, &projects)
	if len(projects) != 2 || projects[0].ID != trip.ID {
		t.Fatalf("projects must be sorted by activity: %+v", projects)
	}
	if projects[0].TodoCount != 1 || projects[0].BlockedCount != 1 || projects[0].DoneCount != 1 {
		t.Fatalf("counts: %+v", projects[0])
	}
	if !projects[0].UpdatedAt.After(trip.UpdatedAt) {
		t.Fatalf("a task change must move the project date: %v then %v", trip.UpdatedAt, projects[0].UpdatedAt)
	}
	var tasks []store.ProjectTask
	sam.call("GET", tasksPath, nil, 200, &tasks)
	if len(tasks) != 3 || tasks[0].ID != tickets.ID || tasks[2].ID != car.ID {
		t.Fatalf("tasks must be sorted by creation: %+v", tasks)
	}

	// --- Another household sees nothing. ---
	stranger.call("GET", tasksPath, nil, 404, nil)
	stranger.call("POST", tasksPath, map[string]any{"title": "x"}, 404, nil)
	stranger.call("PATCH", ticketsPath, map[string]any{"title": "x"}, 404, nil)
	stranger.call("DELETE", ticketsPath, nil, 404, nil)
	stranger.call("PATCH", "/api/v1/projects/"+trip.ID.Hex(), map[string]any{"name": "x"}, 404, nil)
	stranger.call("DELETE", "/api/v1/projects/"+trip.ID.Hex(), nil, 404, nil)
	var strangerProjects []store.Project
	stranger.call("GET", "/api/v1/projects", nil, 200, &strangerProjects)
	if len(strangerProjects) != 0 {
		t.Fatalf("stranger sees projects: %+v", strangerProjects)
	}

	// --- Deleting a member removes them from the assignees. ---
	alex.call("PATCH", tasksPath+"/"+hotel.ID.Hex(), map[string]any{"assigneeIds": []string{samID, alexID}}, 200, nil)
	alex.call("DELETE", "/api/v1/admin/users/"+samID, nil, 204, nil)
	alex.call("GET", tasksPath, nil, 200, &tasks)
	for _, task := range tasks {
		for _, id := range task.AssigneeIDs {
			if id.Hex() == samID {
				t.Fatalf("a deleted member is still assigned: %+v", task)
			}
		}
	}

	// --- Delete a task, then the project with its tasks. ---
	alex.call("DELETE", tasksPath+"/"+hotel.ID.Hex(), nil, 204, nil)
	alex.call("DELETE", tasksPath+"/"+hotel.ID.Hex(), nil, 404, nil)
	alex.call("DELETE", "/api/v1/projects/"+trip.ID.Hex(), nil, 204, nil)
	alex.call("GET", tasksPath, nil, 404, nil)
	count, err := server.store.CountProjectTasks(context.Background(), me.Household.ID, trip.ID)
	if err != nil || count != 0 {
		t.Fatalf("tasks of a deleted project: %d %v", count, err)
	}
}

func TestProjectLimits(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	var me meResponse
	alex.call("GET", "/api/v1/me", nil, 200, &me)
	ctx := context.Background()

	// Fill straight in the store: 500 HTTP calls would make the test slow.
	var project store.Project
	alex.call("POST", "/api/v1/projects", map[string]string{"name": "Big"}, 201, &project)
	for range maxTasksPerProject {
		task := &store.ProjectTask{HouseholdID: me.Household.ID, ProjectID: project.ID, Title: "x", Status: store.TaskStatusTodo}
		if err := server.store.CreateProjectTask(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	alex.call("POST", "/api/v1/projects/"+project.ID.Hex()+"/tasks", map[string]string{"title": "one more"}, 400, nil)

	for range maxProjectsPerHousehold - 1 {
		if err := server.store.CreateProject(ctx, &store.Project{HouseholdID: me.Household.ID, Name: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	alex.call("POST", "/api/v1/projects", map[string]string{"name": "one more"}, 400, nil)
}
