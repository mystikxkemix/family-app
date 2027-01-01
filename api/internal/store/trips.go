package store

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// --- Trips --------------------------------------------------------------------

// tripParts are the collections of the documents below a trip.
func (s *Store) tripParts() []*mongo.Collection {
	return []*mongo.Collection{s.tripStops, s.tripOptions, s.tripSights, s.tripTasks, s.tripExpenses, s.tripFiles}
}

// Trips returns the household trips, most recently changed first.
func (s *Store) Trips(ctx context.Context, householdID bson.ObjectID) ([]Trip, error) {
	return findAll[Trip](ctx, s.trips, bson.M{"householdId": householdID},
		options.Find().SetSort(bson.D{{Key: "updatedAt", Value: -1}}))
}

// CountTrips returns how many trips a household has.
func (s *Store) CountTrips(ctx context.Context, householdID bson.ObjectID) (int64, error) {
	return s.trips.CountDocuments(ctx, bson.M{"householdId": householdID})
}

// TripByID returns one trip of a household.
func (s *Store) TripByID(ctx context.Context, householdID, id bson.ObjectID) (*Trip, error) {
	return findOne[Trip](ctx, s.trips, scoped(householdID, id))
}

// CreateTrip inserts a trip and fills its ID and dates.
func (s *Store) CreateTrip(ctx context.Context, trip *Trip) error {
	now := Now()
	trip.ID = bson.NewObjectID()
	trip.CreatedAt = now
	trip.UpdatedAt = now
	return insertOne(ctx, s.trips, trip)
}

// UpdateTrip applies an update to a trip, which moves its "updated" date.
func (s *Store) UpdateTrip(ctx context.Context, householdID, id bson.ObjectID, update bson.M) error {
	_, err := updateOne[Trip](ctx, s.trips, scoped(householdID, id), withUpdatedAt(update))
	return err
}

// TouchTrip moves the "updated" date of a trip, after a change below it.
func (s *Store) TouchTrip(ctx context.Context, householdID, id bson.ObjectID) error {
	_, err := s.trips.UpdateOne(ctx, scoped(householdID, id), bson.M{"$set": bson.M{"updatedAt": Now()}})
	return err
}

// DeleteTrip deletes a trip and everything below it.
func (s *Store) DeleteTrip(ctx context.Context, householdID, id bson.ObjectID) error {
	if err := deleteOne(ctx, s.trips, scoped(householdID, id)); err != nil {
		return err
	}
	for _, collection := range s.tripParts() {
		if _, err := collection.DeleteMany(ctx, bson.M{"householdId": householdID, "tripId": id}); err != nil {
			return err
		}
	}
	return nil
}

// removeFromTrips takes a deleted user out of the hearts and the checklists.
// Their expenses keep "paidBy".
func (s *Store) removeFromTrips(ctx context.Context, userID bson.ObjectID) error {
	for _, collection := range []*mongo.Collection{s.trips, s.tripOptions, s.tripSights} {
		if _, err := collection.UpdateMany(ctx, bson.M{"interestedUserIds": userID},
			bson.M{"$pull": bson.M{"interestedUserIds": userID}}); err != nil {
			return err
		}
	}
	_, err := s.tripTasks.UpdateMany(ctx, bson.M{"assigneeId": userID.Hex()}, bson.M{"$set": bson.M{"assigneeId": ""}})
	return err
}

// --- Parts of a trip ----------------------------------------------------------

// TripParts is the access to one kind of document below a trip. Every query is
// scoped to the household and the trip.
type TripParts[T any, P interface {
	*T
	Part() *TripPart
}] struct {
	collection *mongo.Collection
	sort       bson.D
	// projection leaves out the big fields when reading; nil reads everything.
	projection any
}

// TripStops are the stops of the trips, in travel order.
func (s *Store) TripStops() TripParts[TripStop, *TripStop] {
	return TripParts[TripStop, *TripStop]{s.tripStops, bson.D{{Key: "position", Value: 1}, {Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}, nil}
}

// TripOptions are the stay and transport options, oldest first.
func (s *Store) TripOptions() TripParts[TripOption, *TripOption] {
	return TripParts[TripOption, *TripOption]{s.tripOptions, oldestFirst(), nil}
}

// TripSights are the things to see, oldest first.
func (s *Store) TripSights() TripParts[TripSight, *TripSight] {
	return TripParts[TripSight, *TripSight]{s.tripSights, oldestFirst(), nil}
}

// TripTasks are the checklist lines, in list order.
func (s *Store) TripTasks() TripParts[TripTask, *TripTask] {
	return TripParts[TripTask, *TripTask]{s.tripTasks, bson.D{{Key: "position", Value: 1}, {Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}, nil}
}

// TripExpenses are the expenses, by date.
func (s *Store) TripExpenses() TripParts[TripExpense, *TripExpense] {
	return TripParts[TripExpense, *TripExpense]{s.tripExpenses, bson.D{{Key: "date", Value: 1}, {Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}, nil}
}

// TripFiles are the PDF files, oldest first, without their bytes. Add them with
// CreateTripFile.
func (s *Store) TripFiles() TripParts[TripFile, *TripFile] {
	return TripParts[TripFile, *TripFile]{s.tripFiles, oldestFirst(), bson.M{"data": 0}}
}

// tripFileDocument is a file with its bytes.
type tripFileDocument struct {
	TripFile `bson:",inline"`
	Data     []byte `bson:"data"`
}

// CreateTripFile inserts a file with its bytes and fills its ID and date.
func (s *Store) CreateTripFile(ctx context.Context, householdID, tripID bson.ObjectID, file *TripFile, data []byte) error {
	file.ID = bson.NewObjectID()
	file.HouseholdID, file.TripID = householdID, tripID
	file.CreatedAt = Now()
	return insertOne(ctx, s.tripFiles, tripFileDocument{*file, data})
}

// TripFileData returns one file with its bytes.
func (s *Store) TripFileData(ctx context.Context, householdID, tripID, id bson.ObjectID) (*TripFile, []byte, error) {
	document, err := findOne[tripFileDocument](ctx, s.tripFiles, bson.M{"_id": id, "householdId": householdID, "tripId": tripID})
	if err != nil {
		return nil, nil, err
	}
	return &document.TripFile, document.Data, nil
}

// TripFilesSize is the total size of the files of a household.
func (s *Store) TripFilesSize(ctx context.Context, householdID bson.ObjectID) (int64, error) {
	cursor, err := s.tripFiles.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"householdId": householdID}}},
		{{Key: "$group", Value: bson.M{"_id": nil, "total": bson.M{"$sum": "$size"}}}},
	})
	if err != nil {
		return 0, err
	}
	var totals []struct {
		Total int64 `bson:"total"`
	}
	if err := cursor.All(ctx, &totals); err != nil || len(totals) == 0 {
		return 0, err
	}
	return totals[0].Total, nil
}

// SetVisitedCountry ticks or unticks a country of the world map by hand.
func (s *Store) SetVisitedCountry(ctx context.Context, householdID bson.ObjectID, code string, visited bool) error {
	operator := "$pull"
	if visited {
		operator = "$addToSet"
	}
	_, err := s.households.UpdateOne(ctx, bson.M{"_id": householdID}, bson.M{operator: bson.M{"visitedCountries": code}})
	return err
}

func oldestFirst() bson.D {
	return bson.D{{Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}
}

// OfTrip returns the documents of one trip.
func (p TripParts[T, P]) OfTrip(ctx context.Context, householdID, tripID bson.ObjectID) ([]T, error) {
	return findAll[T](ctx, p.collection, bson.M{"householdId": householdID, "tripId": tripID}, p.find())
}

// find is the options of a list query.
func (p TripParts[T, P]) find() *options.FindOptionsBuilder {
	return options.Find().SetSort(p.sort).SetProjection(p.projection)
}

// OfHousehold returns the documents of all the trips of a household.
func (p TripParts[T, P]) OfHousehold(ctx context.Context, householdID bson.ObjectID) ([]T, error) {
	return findAll[T](ctx, p.collection, bson.M{"householdId": householdID}, p.find())
}

// Count returns how many documents a trip has.
func (p TripParts[T, P]) Count(ctx context.Context, householdID, tripID bson.ObjectID) (int64, error) {
	return p.collection.CountDocuments(ctx, bson.M{"householdId": householdID, "tripId": tripID})
}

// ByID returns one document of a trip.
func (p TripParts[T, P]) ByID(ctx context.Context, householdID, tripID, id bson.ObjectID) (*T, error) {
	return findOne[T](ctx, p.collection, bson.M{"_id": id, "householdId": householdID, "tripId": tripID},
		options.FindOne().SetProjection(p.projection))
}

// Create inserts a document and fills its ID and date.
func (p TripParts[T, P]) Create(ctx context.Context, householdID, tripID bson.ObjectID, document P) error {
	part := document.Part()
	part.ID = bson.NewObjectID()
	part.HouseholdID, part.TripID = householdID, tripID
	part.CreatedAt = Now()
	return insertOne(ctx, p.collection, document)
}

// Update applies an update to one document of a trip.
func (p TripParts[T, P]) Update(ctx context.Context, householdID, tripID, id bson.ObjectID, update bson.M) error {
	return p.UpdateMany(ctx, householdID, tripID, bson.M{"_id": id}, update)
}

// UpdateMany applies an update to the documents of a trip that match filter.
func (p TripParts[T, P]) UpdateMany(ctx context.Context, householdID, tripID bson.ObjectID, filter, update bson.M) error {
	filter["householdId"], filter["tripId"] = householdID, tripID
	_, err := p.collection.UpdateMany(ctx, filter, update)
	return err
}

// Delete removes one document of a trip.
func (p TripParts[T, P]) Delete(ctx context.Context, householdID, tripID, id bson.ObjectID) error {
	return deleteOne(ctx, p.collection, bson.M{"_id": id, "householdId": householdID, "tripId": tripID})
}

// DeleteMany removes the documents of a trip that match filter.
func (p TripParts[T, P]) DeleteMany(ctx context.Context, householdID, tripID bson.ObjectID, filter bson.M) error {
	filter["householdId"], filter["tripId"] = householdID, tripID
	_, err := p.collection.DeleteMany(ctx, filter)
	return err
}
