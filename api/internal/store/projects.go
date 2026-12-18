package store

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// --- Projects -----------------------------------------------------------------

// Projects returns the household projects, newest activity first, with their
// task counts per status.
func (s *Store) Projects(ctx context.Context, householdID bson.ObjectID) ([]Project, error) {
	projects, err := findAll[Project](ctx, s.projects, bson.M{"householdId": householdID},
		options.Find().SetSort(bson.D{{Key: "updatedAt", Value: -1}}))
	if err != nil || len(projects) == 0 {
		return projects, err
	}

	cursor, err := s.tasks.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"householdId": householdID}}},
		{{Key: "$group", Value: bson.M{
			"_id":   bson.M{"projectId": "$projectId", "status": "$status"},
			"count": bson.M{"$sum": 1},
		}}},
	})
	if err != nil {
		return nil, err
	}
	var counts []struct {
		Key struct {
			ProjectID bson.ObjectID `bson:"projectId"`
			Status    string        `bson:"status"`
		} `bson:"_id"`
		Count int64 `bson:"count"`
	}
	if err := cursor.All(ctx, &counts); err != nil {
		return nil, err
	}

	indexByID := make(map[bson.ObjectID]int, len(projects))
	for i := range projects {
		indexByID[projects[i].ID] = i
	}
	for _, count := range counts {
		i, ok := indexByID[count.Key.ProjectID]
		if !ok {
			continue
		}
		switch count.Key.Status {
		case TaskStatusBlocked:
			projects[i].BlockedCount += count.Count
		case TaskStatusDone:
			projects[i].DoneCount += count.Count
		default:
			projects[i].TodoCount += count.Count
		}
	}
	return projects, nil
}

// CountProjects returns how many projects a household has.
func (s *Store) CountProjects(ctx context.Context, householdID bson.ObjectID) (int64, error) {
	return s.projects.CountDocuments(ctx, bson.M{"householdId": householdID})
}

// ProjectByID returns one project of a household.
func (s *Store) ProjectByID(ctx context.Context, householdID, id bson.ObjectID) (*Project, error) {
	return findOne[Project](ctx, s.projects, scoped(householdID, id))
}

// CreateProject inserts a project and fills its ID and dates.
func (s *Store) CreateProject(ctx context.Context, project *Project) error {
	now := Now()
	project.ID = bson.NewObjectID()
	project.CreatedAt = now
	project.UpdatedAt = now
	return insertOne(ctx, s.projects, project)
}

// UpdateProject sets fields on a project and returns it.
func (s *Store) UpdateProject(ctx context.Context, householdID, id bson.ObjectID, set bson.M) (*Project, error) {
	set["updatedAt"] = Now()
	return updateOne[Project](ctx, s.projects, scoped(householdID, id), bson.M{"$set": set})
}

// DeleteProject deletes a project and all its tasks.
func (s *Store) DeleteProject(ctx context.Context, householdID, id bson.ObjectID) error {
	if err := deleteOne(ctx, s.projects, scoped(householdID, id)); err != nil {
		return err
	}
	_, err := s.tasks.DeleteMany(ctx, bson.M{"householdId": householdID, "projectId": id})
	return err
}

// touchProject moves the project "updated" date, so the clients sort projects by activity.
func (s *Store) touchProject(ctx context.Context, householdID, id bson.ObjectID) error {
	_, err := s.projects.UpdateOne(ctx, scoped(householdID, id), bson.M{"$set": bson.M{"updatedAt": Now()}})
	return err
}

// --- Tasks --------------------------------------------------------------------

// ProjectTasks returns the tasks of a project, oldest first.
func (s *Store) ProjectTasks(ctx context.Context, householdID, projectID bson.ObjectID) ([]ProjectTask, error) {
	return findAll[ProjectTask](ctx, s.tasks, bson.M{"householdId": householdID, "projectId": projectID},
		options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}}))
}

// CountProjectTasks returns how many tasks a project has.
func (s *Store) CountProjectTasks(ctx context.Context, householdID, projectID bson.ObjectID) (int64, error) {
	return s.tasks.CountDocuments(ctx, bson.M{"householdId": householdID, "projectId": projectID})
}

// ProjectTaskByID returns one task of a project.
func (s *Store) ProjectTaskByID(ctx context.Context, householdID, projectID, id bson.ObjectID) (*ProjectTask, error) {
	return findOne[ProjectTask](ctx, s.tasks, bson.M{"_id": id, "householdId": householdID, "projectId": projectID})
}

// CreateProjectTask inserts a task and fills its ID and dates.
func (s *Store) CreateProjectTask(ctx context.Context, task *ProjectTask) error {
	now := Now()
	task.ID = bson.NewObjectID()
	task.CreatedAt = now
	task.UpdatedAt = now
	if task.AssigneeIDs == nil {
		task.AssigneeIDs = []bson.ObjectID{}
	}
	if err := insertOne(ctx, s.tasks, task); err != nil {
		return err
	}
	return s.touchProject(ctx, task.HouseholdID, task.ProjectID)
}

// UpdateProjectTask applies an update to a task of a project and returns it.
func (s *Store) UpdateProjectTask(ctx context.Context, householdID, projectID, id bson.ObjectID, update bson.M) (*ProjectTask, error) {
	filter := bson.M{"_id": id, "householdId": householdID, "projectId": projectID}
	task, err := updateOne[ProjectTask](ctx, s.tasks, filter, withUpdatedAt(update))
	if err != nil {
		return nil, err
	}
	return task, s.touchProject(ctx, householdID, projectID)
}

// DeleteProjectTask deletes one task of a project.
func (s *Store) DeleteProjectTask(ctx context.Context, householdID, projectID, id bson.ObjectID) error {
	filter := bson.M{"_id": id, "householdId": householdID, "projectId": projectID}
	if err := deleteOne(ctx, s.tasks, filter); err != nil {
		return err
	}
	return s.touchProject(ctx, householdID, projectID)
}
