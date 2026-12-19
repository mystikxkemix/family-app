package store

import (
	"context"
	"os"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Documents written before the manual order have no position: they keep their
// creation order, new ones come after them, and a reorder gives everyone a
// position.
func TestOldListsKeepTheirOrder(t *testing.T) {
	uri := os.Getenv("TEST_MONGODB_URI")
	if uri == "" {
		t.Skip("TEST_MONGODB_URI is not set")
	}
	ctx := context.Background()
	st, err := Open(ctx, uri, "family_test_"+bson.NewObjectID().Hex())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = st.DropDatabase(ctx)
		_ = st.Close(ctx)
	})

	household := bson.NewObjectID()
	names := func() []string {
		lists, err := st.Lists(ctx, household)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, len(lists))
		for i, list := range lists {
			out[i] = list.Name
		}
		return out
	}
	for _, name := range []string{"Old1", "Old2"} {
		if err := st.CreateList(ctx, &List{HouseholdID: household, Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	// Remove the positions, like documents created before the feature.
	if _, err := st.lists.UpdateMany(ctx, bson.M{"householdId": household}, bson.M{"$unset": bson.M{"position": ""}}); err != nil {
		t.Fatal(err)
	}
	fresh := &List{HouseholdID: household, Name: "New"}
	if err := st.CreateList(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	if got := names(); len(got) != 3 || got[0] != "Old1" || got[1] != "Old2" || got[2] != "New" {
		t.Fatalf("old data order: %v", got)
	}

	lists, _ := st.Lists(ctx, household)
	if err := st.ReorderLists(ctx, household, []bson.ObjectID{lists[2].ID, lists[0].ID}); err != nil {
		t.Fatal(err)
	}
	if got := names(); len(got) != 3 || got[0] != "New" || got[1] != "Old2" || got[2] != "Old1" {
		t.Fatalf("after reorder: %v", got)
	}
}
