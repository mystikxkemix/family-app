package store

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var newestDownloads = bson.D{{Key: "grabbedAt", Value: -1}, {Key: "_id", Value: -1}}

// Downloads returns the downloads of a household, newest first.
func (s *Store) Downloads(ctx context.Context, householdID bson.ObjectID, limit int64) ([]Download, error) {
	return findAll[Download](ctx, s.downloads, bson.M{"householdId": householdID},
		options.Find().SetSort(newestDownloads).SetLimit(limit))
}

// MediaDownloads returns the downloads of a title, newest first.
func (s *Store) MediaDownloads(ctx context.Context, householdID, mediaID bson.ObjectID) ([]Download, error) {
	return findAll[Download](ctx, s.downloads, bson.M{"householdId": householdID, "mediaId": mediaID},
		options.Find().SetSort(newestDownloads))
}

// DownloadByID returns one download of a household.
func (s *Store) DownloadByID(ctx context.Context, householdID, id bson.ObjectID) (*Download, error) {
	return findOne[Download](ctx, s.downloads, scoped(householdID, id))
}

// DownloadByClientID returns the download of a tool with a download client id.
func (s *Store) DownloadByClientID(ctx context.Context, householdID bson.ObjectID, tool, downloadID string) (*Download, error) {
	return findOne[Download](ctx, s.downloads, bson.M{"householdId": householdID, "tool": tool, "downloadId": downloadID})
}

// DownloadByProwlarrID returns the download of a Prowlarr history id.
func (s *Store) DownloadByProwlarrID(ctx context.Context, householdID bson.ObjectID, id int) (*Download, error) {
	return findOne[Download](ctx, s.downloads, bson.M{"householdId": householdID, "prowlarrIds": id})
}

// DownloadsByTitle returns the downloads with a release title key, newest first.
func (s *Store) DownloadsByTitle(ctx context.Context, householdID bson.ObjectID, titleKey string) ([]Download, error) {
	return findAll[Download](ctx, s.downloads, bson.M{"householdId": householdID, "titleKey": titleKey},
		options.Find().SetSort(newestDownloads))
}

// UnlinkedDownloads returns the downloads the sync may still link to a title.
func (s *Store) UnlinkedDownloads(ctx context.Context, householdID bson.ObjectID) ([]Download, error) {
	filter := bson.M{
		"householdId": householdID, "mediaId": bson.M{"$exists": false},
		"linkedByHand": bson.M{"$ne": true},
	}
	return findAll[Download](ctx, s.downloads, filter)
}

// PendingDownloads returns the downloads of a tool that have no result yet:
// downloading or unknown.
func (s *Store) PendingDownloads(ctx context.Context, householdID bson.ObjectID, tool string) ([]Download, error) {
	filter := bson.M{
		"householdId": householdID, "tool": tool,
		"state": bson.M{"$in": []string{DownloadDownloading, DownloadUnknown}},
	}
	return findAll[Download](ctx, s.downloads, filter)
}

// SaveDownload inserts a download (zero ID) or replaces it.
func (s *Store) SaveDownload(ctx context.Context, download *Download) error {
	if download.ID.IsZero() {
		download.ID = bson.NewObjectID()
		if err := insertOne(ctx, s.downloads, download); err != nil {
			download.ID = bson.ObjectID{}
			return err
		}
		return nil
	}
	_, err := s.downloads.ReplaceOne(ctx, scoped(download.HouseholdID, download.ID), download)
	return err
}

// DeleteDownload removes a download (merged into another one).
func (s *Store) DeleteDownload(ctx context.Context, householdID, id bson.ObjectID) error {
	return deleteOne(ctx, s.downloads, scoped(householdID, id))
}

// MoveDownloads links the downloads of a title to another one.
func (s *Store) MoveDownloads(ctx context.Context, householdID, from, to bson.ObjectID) error {
	_, err := s.downloads.UpdateMany(ctx, bson.M{"householdId": householdID, "mediaId": from},
		bson.M{"$set": bson.M{"mediaId": to}})
	return err
}

// UnlinkDownloads keeps the downloads of a deleted title, without the link.
func (s *Store) UnlinkDownloads(ctx context.Context, householdID, mediaID bson.ObjectID) error {
	_, err := s.downloads.UpdateMany(ctx, bson.M{"householdId": householdID, "mediaId": mediaID},
		bson.M{"$unset": bson.M{"mediaId": "", "linkedByHand": ""}})
	return err
}

// AppDownloadHouseholds returns the households that sent a download from the app.
func (s *Store) AppDownloadHouseholds(ctx context.Context) ([]bson.ObjectID, error) {
	var ids []bson.ObjectID
	err := s.downloads.Distinct(ctx, "householdId", bson.M{"requestedBy": bson.M{"$exists": true}}).Decode(&ids)
	return ids, err
}

// DownloadsSyncedAt returns how far a tool's history was read for a household,
// zero when never.
func (s *Store) DownloadsSyncedAt(ctx context.Context, householdID bson.ObjectID, tool string) (time.Time, error) {
	var entry struct {
		At time.Time `bson:"at"`
	}
	err := s.downloadSyncs.FindOne(ctx, bson.M{"_id": householdID.Hex() + ":" + tool}).Decode(&entry)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return time.Time{}, nil
	}
	return entry.At, err
}

// SetDownloadsSyncedAt saves how far a tool's history was read.
func (s *Store) SetDownloadsSyncedAt(ctx context.Context, householdID bson.ObjectID, tool string, at time.Time) error {
	_, err := s.downloadSyncs.UpdateOne(ctx, bson.M{"_id": householdID.Hex() + ":" + tool},
		bson.M{"$set": bson.M{"at": at}}, options.UpdateOne().SetUpsert(true))
	return err
}
