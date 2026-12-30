// Removed files: Radarr/Sonarr deleted them, Jellyfin is only told to look
// again. Nothing is ever deleted through Jellyfin.

package jellyfin

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// Location is where the files of an item are. The path stays in this package.
type Location struct{ path string }

// Present returns the items Jellyfin still has among ids, with their location.
func (c *Client) Present(ctx context.Context, ids []string) ([]string, []Location, error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	query := url.Values{"Ids": {strings.Join(ids, ",")}, "Fields": {"Path"}, "enableImages": {"false"}}
	var page itemsPage
	if err := c.get(ctx, "/Items", query, &page); err != nil {
		return nil, nil, err
	}
	present := make([]string, 0, len(page.Items))
	locations := make([]Location, 0, len(page.Items))
	for _, item := range page.Items {
		present = append(present, item.ID)
		if item.Path != "" {
			locations = append(locations, Location{path: item.Path})
		}
	}
	return present, locations, nil
}

// ReportDeleted tells Jellyfin that files are gone, so it scans those places.
func (c *Client) ReportDeleted(ctx context.Context, locations []Location) error {
	return c.report(ctx, locations, "Deleted")
}

// ReportModified tells Jellyfin that the content of places changed: a show that
// stays but lost some of its files.
func (c *Client) ReportModified(ctx context.Context, locations []Location) error {
	return c.report(ctx, locations, "Modified")
}

func (c *Client) report(ctx context.Context, locations []Location, updateType string) error {
	if len(locations) == 0 {
		return nil
	}
	updates := make([]map[string]string, 0, len(locations))
	for _, location := range locations {
		updates = append(updates, map[string]string{"Path": location.path, "UpdateType": updateType})
	}
	return c.send(ctx, c.http, http.MethodPost, "/Library/Media/Updated", nil, map[string]any{"Updates": updates}, nil)
}
