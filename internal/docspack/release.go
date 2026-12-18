package docspack

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// MaxNameBytes is the length of the pack's short name.
	MaxNameBytes = 64
	// MaxReleases is the number of releases a pack records.
	MaxReleases = 10000
	// ChangelogRoute is the changelog a server uses when the manifest names
	// none: a CHANGELOG.md at the top of the documentation.
	ChangelogRoute = "CHANGELOG.md"
)

var (
	nameRE     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	versionRE  = regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
	revisionRE = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
)

// Version is a release version, vMAJOR.MINOR.PATCH, with no pre-release or
// build part: the only kind a release of a documentation set has here.
type Version [3]int

// ParseVersion reads "v1.2.3".
func ParseVersion(s string) (Version, bool) {
	m := versionRE.FindStringSubmatch(s)
	if m == nil {
		return Version{}, false
	}
	var v Version
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1]) // at most nine digits: no overflow
	}
	return v, true
}

// Compare returns -1, 0 or 1 as v is older than, the same as or newer than w.
func (v Version) Compare(w Version) int {
	for i := range v {
		if v[i] != w[i] {
			if v[i] < w[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func (v Version) String() string { return fmt.Sprintf("v%d.%d.%d", v[0], v[1], v[2]) }

// ParseReleases reads the releases of a documentation set, one per line:
// a tag and the time it was released, RFC 3339, as git prints them with
//
//	git for-each-ref --format='%(refname:short) %(creatordate:iso-strict)' 'refs/tags/v*'
//
// creatordate is the tagger's time for an annotated tag and the commit's for
// a lightweight one, so a release is dated by its tag wherever the tag has a
// date of its own. Blank lines are skipped, and so
// is a tag that is not vMAJOR.MINOR.PATCH, since only those are releases. A
// release tag whose time does not parse is an error, as is a tag listed
// twice. The result is sorted newest version first, whatever the order of
// the lines: two tags of one commit, or released in another order than their
// versions, are still in version order.
func ParseReleases(r io.Reader) ([]Release, error) {
	var out []Release
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		tag, date, _ := strings.Cut(line, " ")
		if _, ok := ParseVersion(tag); !ok {
			continue
		}
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(date))
		if err != nil {
			return nil, fmt.Errorf("line %d: tag %s: release time %q is not RFC 3339", n, tag, strings.TrimSpace(date))
		}
		if seen[tag] {
			return nil, fmt.Errorf("line %d: tag %s is listed twice", n, tag)
		}
		seen[tag] = true
		if len(out) == MaxReleases {
			return nil, fmt.Errorf("more than %d releases", MaxReleases)
		}
		out = append(out, Release{Version: tag, Date: t.UTC().Format(time.RFC3339)})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	sortReleases(out)
	return out, nil
}

func sortReleases(rs []Release) {
	sort.SliceStable(rs, func(i, j int) bool {
		a, _ := ParseVersion(rs[i].Version)
		b, _ := ParseVersion(rs[j].Version)
		return a.Compare(b) > 0
	})
}

// checkRelease holds the release fields of a manifest to the format. routes
// are the documents of the pack, which the changelog must be one of.
func checkRelease(m *Manifest, routes map[string]int) error {
	if m.Name != "" && (len(m.Name) > MaxNameBytes || !nameRE.MatchString(m.Name)) {
		return fmt.Errorf("name %q is not 1-%d letters, digits, '.', '_' or '-', starting with a letter or digit", m.Name, MaxNameBytes)
	}
	if m.Version != "" {
		if _, ok := ParseVersion(m.Version); !ok {
			return fmt.Errorf("version %q is not vMAJOR.MINOR.PATCH", m.Version)
		}
	}
	if m.Revision != "" && !revisionRE.MatchString(m.Revision) {
		return fmt.Errorf("revision %q is not 7-64 lower-case hex digits", m.Revision)
	}
	if m.Changelog != "" {
		if err := ValidRoute(m.Changelog); err != nil {
			return fmt.Errorf("changelog: %w", err)
		}
		if _, ok := routes[m.Changelog]; !ok {
			return fmt.Errorf("changelog %q is not a document of the pack", m.Changelog)
		}
	}
	if len(m.Releases) > MaxReleases {
		return fmt.Errorf("%d releases; at most %d", len(m.Releases), MaxReleases)
	}
	var prev Version
	for i, r := range m.Releases {
		v, ok := ParseVersion(r.Version)
		if !ok {
			return fmt.Errorf("release %d: version %q is not vMAJOR.MINOR.PATCH", i, r.Version)
		}
		if _, err := time.Parse(time.RFC3339, r.Date); err != nil {
			return fmt.Errorf("release %s: date %q is not RFC 3339", r.Version, r.Date)
		}
		if i > 0 && v.Compare(prev) >= 0 {
			return fmt.Errorf("releases are not in descending order of version at %s", r.Version)
		}
		prev = v
	}
	return nil
}

// ChangelogEntry is one "## ..." part of the changelog: a release heading
// ("## v1.2.3", Version set) or another one ("## Unreleased").
type ChangelogEntry struct {
	Heading string
	Version Version
	// Versioned says whether the heading is a release version.
	Versioned bool
	// Start and End are byte offsets of the part, heading included, into the
	// changelog's text: End is where the next part of the same or a higher
	// level starts.
	Start, End int
}

// Changelog returns the changelog's route, its text and its "## " parts in
// the order of the document (newest first, by the convention of a
// changelog). The route is the manifest's, else ChangelogRoute when the pack
// has that document; ok is false when the pack has no changelog.
func (p *Pack) Changelog() (route string, data []byte, entries []ChangelogEntry, ok bool) {
	route = p.Manifest.Changelog
	if route == "" {
		route = ChangelogRoute
	}
	i, found := p.routes[route]
	if !found {
		return "", nil, nil, false
	}
	d := &p.Manifest.Docs[i]
	data = p.docs[i].data
	for _, s := range d.Sections {
		if s.Level != 2 || len(s.Heading) == 0 {
			continue
		}
		h := s.Heading[len(s.Heading)-1]
		e := ChangelogEntry{Heading: h, Start: s.Start, End: s.SubtreeEnd}
		// "v1.2.3", "v1.2.3 (2026-12-18)", "[v1.2.3](link)": the first word,
		// without link brackets, names the version.
		first, _, _ := strings.Cut(strings.TrimSpace(h), " ")
		first = strings.TrimPrefix(first, "[")
		if j := strings.IndexByte(first, ']'); j >= 0 {
			first = first[:j]
		}
		e.Version, e.Versioned = ParseVersion(first)
		entries = append(entries, e)
	}
	return route, data, entries, true
}
