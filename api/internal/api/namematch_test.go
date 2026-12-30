package api

import (
	"fmt"
	"testing"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestLinkByName(t *testing.T) {
	title := func(kind, name string, year int) store.Media {
		return store.Media{ID: bson.NewObjectID(), Kind: kind, Title: name, Year: year}
	}
	movie, show := store.MediaKindMovie, store.MediaKindShow
	titles := []store.Media{
		title(movie, "Alien", 1979), title(movie, "Alien Resurrection", 1997),
		title(movie, "L'Été meurtrier", 1983), title(movie, "Twin", 2000), title(movie, "Twin", 2000),
		title(show, "Grey's Anatomy", 2005), title(show, "Doctor Who", 2005), title(show, "Shōgun", 0),
	}
	number := func(n *int) string {
		if n == nil {
			return "-"
		}
		return fmt.Sprint(*n)
	}
	for release, want := range map[string]string{
		"Alien.1979.1080p":            "Alien - -",
		"alien 1979":                  "Alien - -",
		"Alien.Resurrection.1997.UHD": "Alien Resurrection - -",
		"Alien.1986.1080p":            "",
		"Alien.Covenant.1979":         "",
		"Alien.1080p":                 "",
		"L.Ete.Meurtrier.1983.FRENCH": "L'Été meurtrier - -",
		"LETE.MEURTRIER.1983":         "L'Été meurtrier - -",
		"Twin.2000.1080p":             "",
		"Greys.Anatomy.S01E02.720p":   "Grey's Anatomy 1 2",
		"Grey.s.Anatomy.2005.S03":     "Grey's Anatomy 3 -",
		"Greys.Anatomy.S01E01E02":     "Grey's Anatomy 1 -",
		"Greys.Anatomy.S01-S03.PACK":  "Grey's Anatomy - -",
		"Shogun.Season.2.1080p":       "Shōgun 2 -",
		"Doctor.Who.1963.S01":         "",
		"Doctor.Who.Confidential.S01": "",
		"Doctor.Who.1080p":            "",
	} {
		download := store.Download{ReleaseTitle: release}
		got := ""
		if linkByName(&download, titles) {
			for _, media := range titles {
				if media.ID == *download.MediaID {
					got = media.Title + " " + number(download.Season) + " " + number(download.Episode)
				}
			}
		}
		if got != want {
			t.Errorf("%s: %q, want %q", release, got, want)
		}
	}
}
