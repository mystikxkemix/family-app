package api

import (
	"context"
	"strings"
	"sync"
	"testing"

	"familyapp/internal/push"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// pushRecord is one push the fake sender got: the device token and the content.
type pushRecord struct {
	token        string
	notification push.Notification
}

// recordingSender is a fake APNs client.
type recordingSender struct {
	mu   sync.Mutex
	sent []pushRecord
}

func (r *recordingSender) Supports(string) bool { return true }

func (r *recordingSender) Send(_ context.Context, token, _, _ string, notification push.Notification) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, pushRecord{token, notification})
	return nil
}

// take flushes the pending batches, returns what was sent and forgets it.
func (r *recordingSender) take(server *Server) []pushRecord {
	server.notifier.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	sent := r.sent
	r.sent = nil
	return sent
}

// tokens lists the device tokens that got a push, in a stable text form.
func tokens(sent []pushRecord) string {
	names := make([]string, 0, len(sent))
	for _, record := range sent {
		names = append(names, record.token)
	}
	return strings.Join(names, ",")
}

func TestTaskAssignedPush(t *testing.T) {
	server, httpServer := newTestServer(t)
	sender := &recordingSender{}
	server.notifier.SetSender(sender)
	ctx := context.Background()

	alex := signUp(t, server, httpServer.URL)
	var me meResponse
	alex.call("GET", "/api/v1/me", nil, 200, &me)
	var defaults map[string]any
	alex.call("GET", "/api/v1/me", nil, 200, &defaults)
	if defaults["user"].(map[string]any)["pushTaskAssigned"] != true {
		t.Fatalf("the setting must be on by default: %v", defaults["user"])
	}
	join := func(name string) (*client, bson.ObjectID) {
		var invite inviteResponse
		alex.call("POST", "/api/v1/household/invites", nil, 201, &invite)
		var answer authResponse
		(&client{t: t, base: httpServer.URL}).call("POST", "/api/v1/auth/register", map[string]string{"username": strings.ToLower(name), "password": "password-2", "displayName": name, "inviteCode": invite.Code}, 201, &answer)
		return &client{t: t, base: httpServer.URL, token: answer.Token}, answer.User.ID
	}
	sam, samID := join("Sam")
	_, kimID := join("Kim")
	alexID := me.User.ID
	for token, id := range map[string]bson.ObjectID{"alex": alexID, "sam": samID, "kim": kimID} {
		if err := server.store.UpsertDevice(ctx, store.Device{Token: token, UserID: id, HouseholdID: me.Household.ID, Topic: "app"}); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(list ...bson.ObjectID) []string {
		result := []string{}
		for _, id := range list {
			result = append(result, id.Hex())
		}
		return result
	}

	var trip store.Project
	alex.call("POST", "/api/v1/projects", map[string]string{"name": "Summer trip", "emoji": "🏖️"}, 201, &trip)
	tasksPath := "/api/v1/projects/" + trip.ID.Hex() + "/tasks"

	// Create with three assignees: Sam and Kim get it, Alex (the actor) does not.
	var first store.ProjectTask
	alex.call("POST", tasksPath, map[string]any{"title": "Book the tickets", "assigneeIds": ids(alexID, samID, kimID)}, 201, &first)
	sent := sender.take(server)
	if len(sent) != 2 || strings.Contains(tokens(sent), "alex") {
		t.Fatalf("want a push to Sam and Kim only, got %s", tokens(sent))
	}
	got := sent[0].notification
	if got.Title != "🏖️ Summer trip" || got.BodyLocKey != "push.task.assigned.one" ||
		strings.Join(got.BodyLocArgs, "|") != "Alex|Book the tickets" ||
		got.ThreadID != "project-"+trip.ID.Hex() ||
		got.Data["kind"] != "task" || got.Data["projectId"] != trip.ID.Hex() || got.Data["taskId"] != first.ID.Hex() {
		t.Fatalf("bad push: %+v", got)
	}

	// Assigning yourself sends nothing.
	alex.call("POST", tasksPath, map[string]any{"title": "Mine", "assigneeIds": ids(alexID)}, 201, nil)
	// No assignee, and a task that is already done: nothing.
	alex.call("POST", tasksPath, map[string]any{"title": "Nobody"}, 201, nil)
	alex.call("POST", tasksPath, map[string]any{"title": "Done already", "status": "done", "assigneeIds": ids(samID)}, 201, nil)
	if sent := sender.take(server); len(sent) != 0 {
		t.Fatalf("want no push, got %s", tokens(sent))
	}

	// An edit that adds one person pushes to that person only.
	firstPath := tasksPath + "/" + first.ID.Hex()
	var second store.ProjectTask
	alex.call("POST", tasksPath, map[string]any{"title": "Rent a car", "assigneeIds": ids(samID)}, 201, &second)
	sender.take(server)
	alex.call("PATCH", tasksPath+"/"+second.ID.Hex(), map[string]any{"assigneeIds": ids(samID, kimID)}, 200, nil)
	if sent := sender.take(server); tokens(sent) != "kim" {
		t.Fatalf("want a push to Kim only, got %s", tokens(sent))
	}

	// Removing someone, a title change or a status change send nothing.
	alex.call("PATCH", firstPath, map[string]any{"assigneeIds": ids(samID)}, 200, nil)
	alex.call("PATCH", firstPath, map[string]any{"title": "Book the train"}, 200, nil)
	alex.call("PATCH", firstPath, map[string]any{"status": "blocked", "blockedReason": "later"}, 200, nil)
	if sent := sender.take(server); len(sent) != 0 {
		t.Fatalf("want no push, got %s", tokens(sent))
	}
	// Sam was removed then added back later: a new assignment, so a push.
	alex.call("PATCH", firstPath, map[string]any{"assigneeIds": ids()}, 200, nil)
	alex.call("PATCH", firstPath, map[string]any{"assigneeIds": ids(samID)}, 200, nil)
	if sent := sender.take(server); tokens(sent) != "sam" {
		t.Fatalf("want one push to Sam, got %s", tokens(sent))
	}
	// A task marked done and assigned in the same edit sends nothing.
	alex.call("PATCH", firstPath, map[string]any{"assigneeIds": ids(samID, kimID), "status": "done"}, 200, nil)
	if sent := sender.take(server); len(sent) != 0 {
		t.Fatalf("want no push for a done task, got %s", tokens(sent))
	}

	// Three tasks for Sam within the window: one batched push.
	for _, title := range []string{"One", "Two", "Three"} {
		alex.call("POST", tasksPath, map[string]any{"title": title, "assigneeIds": ids(samID)}, 201, nil)
	}
	sent = sender.take(server)
	if len(sent) != 1 || sent[0].token != "sam" {
		t.Fatalf("want one batched push to Sam, got %s", tokens(sent))
	}
	got = sent[0].notification
	if got.BodyLocKey != "push.task.assigned.many" || strings.Join(got.BodyLocArgs, "|") != "Alex|3" ||
		got.Data["kind"] != "project" || got.Data["taskId"] != "" || got.Data["projectId"] != trip.ID.Hex() {
		t.Fatalf("bad batched push: %+v", got)
	}

	// Another project is another push.
	var repair store.Project
	alex.call("POST", "/api/v1/projects", map[string]string{"name": "Repairs"}, 201, &repair)
	alex.call("POST", tasksPath, map[string]any{"title": "Again", "assigneeIds": ids(samID)}, 201, nil)
	alex.call("POST", "/api/v1/projects/"+repair.ID.Hex()+"/tasks", map[string]any{"title": "Fix", "assigneeIds": ids(samID)}, 201, nil)
	sent = sender.take(server)
	if len(sent) != 2 {
		t.Fatalf("want one push per project, got %s", tokens(sent))
	}
	for _, record := range sent {
		if record.notification.BodyLocKey != "push.task.assigned.one" {
			t.Fatalf("one task per project: %+v", record.notification)
		}
	}
	if title := sent[0].notification.Title + sent[1].notification.Title; !strings.Contains(title, "Repairs") || !strings.Contains(title, "🏖️ Summer trip") {
		t.Fatalf("project name in the title (no emoji: name only): %s", title)
	}

	// The switch: Sam turns it off and gets nothing; Kim still does.
	var updated store.User
	sam.call("PATCH", "/api/v1/me", map[string]any{"pushTaskAssigned": "no"}, 400, nil)
	sam.call("PATCH", "/api/v1/me", map[string]any{"pushTaskAssigned": false}, 200, &updated)
	var raw map[string]any
	sam.call("GET", "/api/v1/me", nil, 200, &raw)
	if user := raw["user"].(map[string]any); user["pushTaskAssigned"] != false {
		t.Fatalf("setting not saved: %v", user)
	}
	alex.call("POST", tasksPath, map[string]any{"title": "Quiet", "assigneeIds": ids(samID, kimID)}, 201, nil)
	if sent := sender.take(server); tokens(sent) != "kim" {
		t.Fatalf("want a push to Kim only, got %s", tokens(sent))
	}
	sam.call("PATCH", "/api/v1/me", map[string]any{"pushTaskAssigned": true}, 200, nil)
	sam.call("GET", "/api/v1/me", nil, 200, &raw)
	if user := raw["user"].(map[string]any); user["pushTaskAssigned"] != true {
		t.Fatalf("setting not saved: %v", user)
	}

	// A failed write sends nothing.
	alex.call("POST", tasksPath, map[string]any{"title": " ", "assigneeIds": ids(samID)}, 400, nil)
	alex.call("PATCH", tasksPath+"/"+bson.NewObjectID().Hex(), map[string]any{"assigneeIds": ids(samID)}, 404, nil)
	if sent := sender.take(server); len(sent) != 0 {
		t.Fatalf("want no push after a failed write, got %s", tokens(sent))
	}
}

func TestDevicesForUsers(t *testing.T) {
	server, httpServer := newTestServer(t)
	ctx := context.Background()
	alex := signUp(t, server, httpServer.URL)
	var me meResponse
	alex.call("GET", "/api/v1/me", nil, 200, &me)
	other := bson.NewObjectID()
	for token, owner := range map[string]bson.ObjectID{"mine": me.User.ID, "theirs": other} {
		if err := server.store.UpsertDevice(ctx, store.Device{Token: token, UserID: owner, HouseholdID: me.Household.ID, Topic: "app"}); err != nil {
			t.Fatal(err)
		}
	}
	devices, err := server.store.DevicesForUsers(ctx, me.Household.ID, []bson.ObjectID{me.User.ID})
	if err != nil || len(devices) != 1 || devices[0].Token != "mine" {
		t.Fatalf("only the asked user: %+v %v", devices, err)
	}
	// Same user id, another household: nothing.
	devices, err = server.store.DevicesForUsers(ctx, bson.NewObjectID(), []bson.ObjectID{me.User.ID})
	if err != nil || len(devices) != 0 {
		t.Fatalf("household filter: %+v %v", devices, err)
	}
	if devices, err = server.store.DevicesForUsers(ctx, me.Household.ID, nil); err != nil || len(devices) != 0 {
		t.Fatalf("empty list: %+v %v", devices, err)
	}
}

func TestNewAssignees(t *testing.T) {
	a, b, c := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()
	cases := []struct {
		name          string
		before, after []bson.ObjectID
		want          int
	}{
		{"created with two", nil, []bson.ObjectID{b, c}, 2},
		{"actor excluded", nil, []bson.ObjectID{a, b}, 1},
		{"unchanged", []bson.ObjectID{b}, []bson.ObjectID{b}, 0},
		{"one added", []bson.ObjectID{b}, []bson.ObjectID{b, c}, 1},
		{"removed", []bson.ObjectID{b, c}, []bson.ObjectID{b}, 0},
	}
	for _, tc := range cases {
		if got := newAssignees(tc.before, tc.after, a); len(got) != tc.want {
			t.Errorf("%s: want %d, got %v", tc.name, tc.want, got)
		}
	}
}
