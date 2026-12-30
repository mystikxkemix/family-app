package api

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"familyapp/internal/store"

	"golang.org/x/text/unicode/norm"
)

// Radarr and Sonarr cannot parse a release of a title they do not have. Such a
// download is linked here, by comparing its release name with the titles of
// the household. These keys are only for this: the stored titleKey (dedupe)
// does not change.

var (
	apostrophes = []string{"'", "’", "‘", "ʼ", "´", "`"}
	ligatures   = strings.NewReplacer("œ", "oe", "æ", "ae", "ß", "ss")

	seasonWord  = regexp.MustCompile(`^s(\d{1,2})((?:e\d{1,3})*)$`)
	episodeWord = regexp.MustCompile(`^e\d{1,3}$`)
)

// nameWords returns the words of a name: lower case, no accents. A name with
// apostrophes has two forms, as releases write "l'été" as "l.ete" or "lete".
func nameWords(name string) [][]string {
	folded := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(ligatures.Replace(strings.ToLower(name))))
	split, joined := folded, folded
	for _, apostrophe := range apostrophes {
		split = strings.ReplaceAll(split, apostrophe, " ")
		joined = strings.ReplaceAll(joined, apostrophe, "")
	}
	forms := [][]string{strings.Fields(titleKey(split))}
	if joined != split {
		forms = append(forms, strings.Fields(titleKey(joined)))
	}
	return forms
}

// nameMatch is what follows a title in a release name.
type nameMatch struct {
	media           store.Media
	length          int // letters of the title: the longest one wins
	season, episode *int
}

// matchTail tells if the words after a title fit its kind: the year for a
// movie, a season for a show (after the year or not).
func matchTail(media store.Media, tail []string) (match nameMatch, ok bool) {
	year := strconv.Itoa(media.Year)
	switch media.Kind {
	case store.MediaKindMovie:
		return match, media.Year > 0 && len(tail) > 0 && tail[0] == year
	case store.MediaKindShow:
		if len(tail) > 0 && len(tail[0]) == 4 && (media.Year == 0 || tail[0] == year) {
			if _, err := strconv.Atoi(tail[0]); err == nil {
				tail = tail[1:]
			}
		}
		if len(tail) == 0 {
			return match, false
		}
		if tail[0] == "season" || tail[0] == "saison" {
			if len(tail) > 1 {
				if season, err := strconv.Atoi(tail[1]); err == nil {
					match.season = &season
				}
			}
			return match, true
		}
		parts := seasonWord.FindStringSubmatch(tail[0])
		if parts == nil {
			return match, false
		}
		// "S01.S02" is several seasons: no season number.
		if len(tail) > 1 && seasonWord.MatchString(tail[1]) {
			return match, true
		}
		season, _ := strconv.Atoi(parts[1])
		match.season = &season
		// One episode only: "S01E01E02" and "S01E01-E02" have no number.
		if strings.Count(parts[2], "e") == 1 && (len(tail) < 2 || !episodeWord.MatchString(tail[1])) {
			episode, _ := strconv.Atoi(parts[2][1:])
			match.episode = &episode
		}
		return match, true
	}
	return match, false
}

// linkByName links a download without a Radarr/Sonarr id to the only title of
// the household that its release name fits.
func linkByName(download *store.Download, titles []store.Media) bool {
	if download.MediaID != nil || download.LinkedByHand || download.ArrID != 0 {
		return false
	}
	releases := nameWords(download.ReleaseTitle)
	var best nameMatch
	ambiguous := false
	for _, media := range titles {
		if download.Kind != "" && download.Kind != media.Kind {
			continue
		}
		for _, title := range nameWords(media.Title) {
			if len(title) == 0 {
				continue
			}
			length := len(strings.Join(title, ""))
			for _, release := range releases {
				if len(release) < len(title) || !slices.Equal(release[:len(title)], title) {
					continue
				}
				match, ok := matchTail(media, release[len(title):])
				switch {
				case !ok || length < best.length:
				case length > best.length:
					match.media, match.length = media, length
					best, ambiguous = match, false
				case best.media.ID != media.ID:
					ambiguous = true
				}
			}
		}
	}
	if best.length == 0 || ambiguous {
		return false
	}
	download.MediaID, download.Kind = &best.media.ID, best.media.Kind
	if download.Season == nil {
		download.Season, download.Episode = best.season, best.episode
	}
	return true
}
