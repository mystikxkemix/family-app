// Identification: the only part of the package that changes Jellyfin. It gives
// an item another identity (title, ids, images). It never deletes, moves or
// renames an item or a file.

package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
)

// IDs are the public ids of a title; 0 / "" when unknown.
type IDs struct {
	TMDB int
	TVDB int
	IMDB string
}

// LinkItem is a movie or a show as needed to compare it with Radarr/Sonarr.
// Unlike Library, it also returns the items without any id.
type LinkItem struct {
	ID    string
	Kind  string
	Title string
	Year  int
	IDs   IDs
	// File is the base name of the video file (movies only) and Folder the
	// base name of the movie or series folder. The full path never leaves
	// this package.
	File   string
	Folder string
	// ImageTag is the tag of the poster, "" without one.
	ImageTag string
}

// SearchResult is one answer of a remote search.
type SearchResult struct {
	IDs      IDs
	Name     string
	Year     int
	Overview string
	ImageURL string
	// raw is the answer as received: Apply sends it back unchanged.
	raw json.RawMessage
}

// linkKinds are the Jellyfin item types of the two kinds.
var linkKinds = map[string]string{KindMovie: "Movie", KindShow: "Series"}

// LinkItems returns every movie and show a user can see, with file names.
func (c *Client) LinkItems(ctx context.Context, userID string) ([]LinkItem, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: no Jellyfin user", ErrUpstream)
	}
	return c.linkItems(ctx, userID, url.Values{"IncludeItemTypes": {"Movie,Series"}})
}

// LinkItem reads one movie or show again; nil when the user cannot see it.
func (c *Client) LinkItem(ctx context.Context, userID, itemID string) (*LinkItem, error) {
	items, err := c.linkItems(ctx, userID, url.Values{"Ids": {itemID}})
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].ID == itemID {
			return &items[i], nil
		}
	}
	return nil, nil
}

func (c *Client) linkItems(ctx context.Context, userID string, filter url.Values) ([]LinkItem, error) {
	filter.Set("Fields", "ProviderIds,ProductionYear,Path")
	filter.Set("enableImages", "true")
	raw, err := c.items(ctx, userID, filter)
	if err != nil {
		return nil, err
	}
	items := make([]LinkItem, 0, len(raw))
	for _, entry := range raw {
		item := LinkItem{
			ID:       entry.ID,
			Title:    strings.TrimSpace(entry.Name),
			Year:     entry.ProductionYear,
			IDs:      idsOf(entry.ProviderIDs),
			ImageTag: entry.ImageTags["Primary"],
		}
		// Jellyfin may run on Windows.
		full := strings.TrimRight(strings.ReplaceAll(entry.Path, `\`, "/"), "/")
		switch entry.Type {
		case "Movie":
			item.Kind = KindMovie
			if full != "" {
				item.File, item.Folder = path.Base(full), baseName(path.Dir(full))
			}
		case "Series":
			item.Kind = KindShow
			item.Folder = baseName(full)
		default:
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

// baseName is path.Base without its "." and "/" answers.
func baseName(value string) string {
	if value == "" {
		return ""
	}
	if name := path.Base(value); name != "." && name != "/" {
		return name
	}
	return ""
}

func idsOf(providers map[string]string) IDs {
	return IDs{TMDB: providerID(providers, "Tmdb"), TVDB: providerID(providers, "Tvdb"), IMDB: imdbID(providers["Imdb"])}
}

// RemoteSearch asks Jellyfin's metadata providers for the title to give to an
// item. name and year may be empty when ids are given.
//
// The answer also holds near matches by name: the caller must check the ids.
// Jellyfin returns nothing for an item locked by its NFO file.
func (c *Client) RemoteSearch(ctx context.Context, kind, itemID, name string, year int, ids IDs) ([]SearchResult, error) {
	providers := map[string]string{}
	if ids.TMDB > 0 {
		providers["Tmdb"] = fmt.Sprint(ids.TMDB)
	}
	if ids.TVDB > 0 {
		providers["Tvdb"] = fmt.Sprint(ids.TVDB)
	}
	if ids.IMDB != "" {
		providers["Imdb"] = ids.IMDB
	}
	info := map[string]any{"ProviderIds": providers}
	if name != "" {
		info["Name"] = name
	}
	if year > 0 {
		info["Year"] = year
	}
	var answer []json.RawMessage
	body := map[string]any{"ItemId": itemID, "SearchInfo": info}
	if err := c.send(ctx, c.slow, http.MethodPost, "/Items/RemoteSearch/"+linkKinds[kind], nil, body, &answer); err != nil {
		return nil, err
	}
	results := make([]SearchResult, 0, len(answer))
	for _, raw := range answer {
		var entry struct {
			Name           string            `json:"Name"`
			ProductionYear int               `json:"ProductionYear"`
			Overview       string            `json:"Overview"`
			ImageURL       string            `json:"ImageUrl"`
			ProviderIDs    map[string]string `json:"ProviderIds"`
		}
		if err := json.Unmarshal(raw, &entry); err != nil {
			return nil, fmt.Errorf("%w: unexpected answer: %v", ErrUpstream, err)
		}
		results = append(results, SearchResult{
			IDs: idsOf(entry.ProviderIDs), Name: entry.Name, Year: entry.ProductionYear,
			Overview: entry.Overview, ImageURL: entry.ImageURL, raw: raw,
		})
	}
	return results, nil
}

// Apply gives a search result to an item, with its images. Jellyfin answers
// when the item is updated.
func (c *Client) Apply(ctx context.Context, itemID string, result SearchResult) error {
	query := url.Values{"replaceAllImages": {"true"}}
	return c.send(ctx, c.slow, http.MethodPost, "/Items/RemoteSearch/Apply/"+url.PathEscape(itemID), query, result.raw, nil)
}
