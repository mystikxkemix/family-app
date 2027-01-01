// Package store keeps all data in MongoDB. Every read and write of shared data
// is scoped to a household, so one household never sees another one's data.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var (
	// ErrNotFound means no document matched (or it belongs to another household).
	ErrNotFound = errors.New("not found")
	// ErrConflict means a unique value (username, token...) is already taken.
	ErrConflict = errors.New("already exists")
	// ErrUnknownID means a reorder named a document that is not in the set.
	ErrUnknownID = errors.New("unknown id")
)

// Store wraps the MongoDB database and its collections.
type Store struct {
	client     *mongo.Client
	db         *mongo.Database
	households *mongo.Collection
	users      *mongo.Collection
	sessions   *mongo.Collection
	invites    *mongo.Collection
	devices    *mongo.Collection
	lists      *mongo.Collection
	listItems  *mongo.Collection
	media      *mongo.Collection
	places     *mongo.Collection
	events     *mongo.Collection
	// mediaDetails caches TMDB details (public data, shared by households).
	mediaDetails *mongo.Collection
	// loginFailures counts failed logins per account and per IP (not per household).
	loginFailures *mongo.Collection
	// budgetMonths holds one household budget per month.
	budgetMonths *mongo.Collection
	// budgetExpenses holds the real spending entries of the budget months.
	budgetExpenses *mongo.Collection
	// gifts holds the gift ideas (gifts.go hides them from the person they are for).
	gifts *mongo.Collection
	// recipes is the recipe book; meals the planned meals (one per date and slot).
	recipes *mongo.Collection
	meals   *mongo.Collection
	// projects and tasks hold the household projects and their tasks.
	projects *mongo.Collection
	tasks    *mongo.Collection
	// chores are the recurring household chores (chores.go).
	chores *mongo.Collection
	// viewings is what each person watched in Jellyfin (history sync).
	viewings *mongo.Collection
	// library is what the household's Jellyfin has.
	library *mongo.Collection
	// dismissedSuggestions are the suggestions hidden with "Not interested".
	dismissedSuggestions *mongo.Collection
	// downloads are the releases sent to the download client; downloadSyncs
	// remembers how far each history was read.
	downloads     *mongo.Collection
	downloadSyncs *mongo.Collection
	// trips are the journeys (trips.go); the other collections hold their parts.
	trips        *mongo.Collection
	tripStops    *mongo.Collection
	tripOptions  *mongo.Collection
	tripSights   *mongo.Collection
	tripTasks    *mongo.Collection
	tripExpenses *mongo.Collection
	// tripFiles holds the PDF tickets, bytes included.
	tripFiles *mongo.Collection
}

// Open connects to MongoDB, checks the connection and creates the indexes.
func Open(ctx context.Context, uri, database string) (*Store, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetServerSelectionTimeout(10 * time.Second))
	if err != nil {
		return nil, fmt.Errorf("connect to MongoDB: %w", err)
	}
	if err := client.Ping(ctx, nil); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, fmt.Errorf("ping MongoDB: %w", err)
	}
	db := client.Database(database)
	s := &Store{
		client:               client,
		db:                   db,
		households:           db.Collection("households"),
		users:                db.Collection("users"),
		sessions:             db.Collection("sessions"),
		invites:              db.Collection("invites"),
		devices:              db.Collection("devices"),
		lists:                db.Collection("lists"),
		listItems:            db.Collection("list_items"),
		media:                db.Collection("media"),
		places:               db.Collection("places"),
		mediaDetails:         db.Collection("media_details"),
		events:               db.Collection("events"),
		loginFailures:        db.Collection("login_failures"),
		budgetMonths:         db.Collection("budget_months"),
		budgetExpenses:       db.Collection("budget_expenses"),
		gifts:                db.Collection("gifts"),
		recipes:              db.Collection("recipes"),
		meals:                db.Collection("meals"),
		viewings:             db.Collection("viewings"),
		library:              db.Collection("library"),
		dismissedSuggestions: db.Collection("dismissed_suggestions"),
		projects:             db.Collection("projects"),
		tasks:                db.Collection("tasks"),
		chores:               db.Collection("chores"),
		downloads:            db.Collection("downloads"),
		downloadSyncs:        db.Collection("download_syncs"),
		trips:                db.Collection("trips"),
		tripStops:            db.Collection("trip_stops"),
		tripOptions:          db.Collection("trip_options"),
		tripSights:           db.Collection("trip_sights"),
		tripTasks:            db.Collection("trip_tasks"),
		tripExpenses:         db.Collection("trip_expenses"),
		tripFiles:            db.Collection("trip_files"),
	}
	if err := s.ensureIndexes(ctx); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, err
	}
	return s, nil
}

// Close disconnects from MongoDB.
func (s *Store) Close(ctx context.Context) error {
	return s.client.Disconnect(ctx)
}

// Ping checks that MongoDB answers. Used by the health check.
func (s *Store) Ping(ctx context.Context) error {
	return s.client.Ping(ctx, nil)
}

// DropDatabase deletes the whole database. Only tests use it.
func (s *Store) DropDatabase(ctx context.Context) error {
	return s.db.Drop(ctx)
}

func (s *Store) ensureIndexes(ctx context.Context) error {
	unique := func() *options.IndexOptionsBuilder { return options.Index().SetUnique(true) }
	// A TTL index with 0 seconds deletes each document at its own expiresAt date.
	expiring := func() *options.IndexOptionsBuilder { return options.Index().SetExpireAfterSeconds(0) }

	indexes := map[*mongo.Collection][]mongo.IndexModel{
		s.users: {
			{Keys: bson.D{{Key: "username", Value: 1}}, Options: unique()},
			{Keys: bson.D{{Key: "householdId", Value: 1}}},
		},
		s.sessions: {
			{Keys: bson.D{{Key: "tokenHash", Value: 1}}, Options: unique()},
			{Keys: bson.D{{Key: "userId", Value: 1}}},
			{Keys: bson.D{{Key: "expiresAt", Value: 1}}, Options: expiring()},
		},
		s.invites: {
			{Keys: bson.D{{Key: "codeHash", Value: 1}}, Options: unique()},
			{Keys: bson.D{{Key: "expiresAt", Value: 1}}, Options: expiring()},
		},
		s.devices: {
			{Keys: bson.D{{Key: "token", Value: 1}}, Options: unique()},
			{Keys: bson.D{{Key: "householdId", Value: 1}}},
		},
		s.lists: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "createdAt", Value: 1}}},
		},
		s.listItems: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "listId", Value: 1}, {Key: "createdAt", Value: 1}}},
		},
		s.media: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "status", Value: 1}, {Key: "createdAt", Value: -1}}},
		},
		s.places: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "status", Value: 1}, {Key: "createdAt", Value: -1}}},
		},
		s.mediaDetails: {
			{Keys: bson.D{{Key: "kind", Value: 1}, {Key: "tmdbId", Value: 1}, {Key: "lang", Value: 1}}, Options: unique()},
			// Details are fetched again after 30 days: ratings change.
			{Keys: bson.D{{Key: "fetchedAt", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(int32(DetailsCacheTTL.Seconds()))},
		},
		s.events: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "startsAt", Value: 1}}},
		},
		s.loginFailures: {
			{Keys: bson.D{{Key: "expiresAt", Value: 1}}, Options: expiring()},
		},
		s.budgetMonths: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "month", Value: -1}}, Options: unique()},
		},
		s.budgetExpenses: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "month", Value: 1}, {Key: "date", Value: -1}}},
		},
		s.gifts: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "forUserId", Value: 1}, {Key: "status", Value: 1}}},
		},
		s.recipes: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "name", Value: 1}}},
		},
		s.meals: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "date", Value: 1}, {Key: "slot", Value: 1}}, Options: unique()},
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "recipeId", Value: 1}}},
		},
		s.projects: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "updatedAt", Value: -1}}},
		},
		s.tasks: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "projectId", Value: 1}, {Key: "createdAt", Value: 1}}},
			// DeleteUser pulls a removed member from every task.
			{Keys: bson.D{{Key: "assigneeIds", Value: 1}}},
		},
		s.chores: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "dueDate", Value: 1}}},
			// DeleteUser takes a removed member out of every rotation.
			{Keys: bson.D{{Key: "rotation", Value: 1}}},
		},
		s.viewings: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "userId", Value: 1}, {Key: "jellyfinItemId", Value: 1}}, Options: unique()},
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "lastPlayedAt", Value: -1}}},
		},
		s.library: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "jellyfinItemId", Value: 1}}, Options: unique()},
		},
		s.dismissedSuggestions: {
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "kind", Value: 1}, {Key: "tmdbId", Value: 1}}, Options: unique()},
		},
	}
	// Unique only on the documents that have the field.
	uniqueWhenSet := func(field string) *options.IndexOptionsBuilder {
		return unique().SetPartialFilterExpression(bson.M{field: bson.M{"$exists": true}})
	}
	indexes[s.downloads] = []mongo.IndexModel{
		{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "grabbedAt", Value: -1}}},
		{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "mediaId", Value: 1}, {Key: "grabbedAt", Value: -1}}},
		{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "titleKey", Value: 1}}},
		{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "tool", Value: 1}, {Key: "downloadId", Value: 1}}, Options: uniqueWhenSet("downloadId")},
		{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "prowlarrIds", Value: 1}}, Options: uniqueWhenSet("prowlarrIds")},
	}
	indexes[s.trips] = []mongo.IndexModel{
		{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "updatedAt", Value: -1}}},
	}
	// Everything below a trip is read trip by trip (and the household first).
	for _, collection := range s.tripParts() {
		indexes[collection] = []mongo.IndexModel{
			{Keys: bson.D{{Key: "householdId", Value: 1}, {Key: "tripId", Value: 1}}},
		}
	}
	for collection, models := range indexes {
		if _, err := collection.Indexes().CreateMany(ctx, models); err != nil {
			return fmt.Errorf("create indexes on %s: %w", collection.Name(), err)
		}
	}
	return nil
}

// Now returns the current time in the precision MongoDB stores (milliseconds),
// so a value read back equals the value written.
func Now() time.Time {
	return time.Now().UTC().Truncate(time.Millisecond)
}

// findAll runs a query and always returns a non-nil slice (JSON "[]", not "null").
func findAll[T any](ctx context.Context, collection *mongo.Collection, filter any, opts ...options.Lister[options.FindOptions]) ([]T, error) {
	cursor, err := collection.Find(ctx, filter, opts...)
	if err != nil {
		return nil, err
	}
	results := []T{}
	if err := cursor.All(ctx, &results); err != nil {
		return nil, err
	}
	return results, nil
}

// findOne decodes one document, mapping "no document" to ErrNotFound.
func findOne[T any](ctx context.Context, collection *mongo.Collection, filter any, opts ...options.Lister[options.FindOneOptions]) (*T, error) {
	var result T
	err := collection.FindOne(ctx, filter, opts...).Decode(&result)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// updateOne applies an update and returns the document after it.
func updateOne[T any](ctx context.Context, collection *mongo.Collection, filter, update any) (*T, error) {
	var result T
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	err := collection.FindOneAndUpdate(ctx, filter, update, opts).Decode(&result)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// deleteOne deletes one document, returning ErrNotFound when nothing matched.
func deleteOne(ctx context.Context, collection *mongo.Collection, filter any) error {
	result, err := collection.DeleteOne(ctx, filter)
	if err != nil {
		return err
	}
	if result.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// insertOne inserts a document, mapping a unique index violation to ErrConflict.
func insertOne(ctx context.Context, collection *mongo.Collection, document any) error {
	_, err := collection.InsertOne(ctx, document)
	if mongo.IsDuplicateKeyError(err) {
		return ErrConflict
	}
	return err
}

// scoped is the filter for one document of a household.
func scoped(householdID, id bson.ObjectID) bson.M {
	return bson.M{"_id": id, "householdId": householdID}
}
