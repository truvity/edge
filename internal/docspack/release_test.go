package docspack

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseVersionAndCompare(t *testing.T) {
	v, ok := ParseVersion("v0.1.169")
	require.True(t, ok)
	assert.Equal(t, Version{0, 1, 169}, v)
	assert.Equal(t, "v0.1.169", v.String())
	for _, bad := range []string{"", "0.1.2", "v1.2", "v1.2.3-rc.1", "v01.2.3", "v1.2.3.4", "v1234567890.0.0", "V1.2.3"} {
		_, ok := ParseVersion(bad)
		assert.False(t, ok, bad)
	}
	a, _ := ParseVersion("v0.1.10")
	b, _ := ParseVersion("v0.1.9")
	assert.Equal(t, 1, a.Compare(b), "numeric, not lexical")
	assert.Equal(t, -1, b.Compare(a))
	same, _ := ParseVersion("v0.1.10")
	assert.Equal(t, 0, a.Compare(same))
}

// The lines are what `git for-each-ref --format='%(refname:short)
// %(creatordate:iso-strict)' 'refs/tags/v*'` prints: sorted by name, and two
// tags may point to one commit (and so carry one time when lightweight).
func TestParseReleases(t *testing.T) {
	in := strings.Join([]string{
		"v0.1.10 2026-12-10T09:00:00+01:00",
		"v0.1.2 2026-12-02T08:00:00Z",
		"v0.1.9 2026-12-09T08:00:00Z",
		"",
		"v0.1.9-rc.1 2026-12-08T08:00:00Z",
		"v4-legacy 2025-01-01T00:00:00Z",
		// Two tags of one commit, the same time; and a release whose tag is
		// older than an earlier version's: the order is the versions'.
		"v0.1.3 2026-12-03T08:00:00Z",
		"v0.1.4 2026-12-03T08:00:00Z",
		"v0.1.1 2026-12-05T08:00:00Z",
	}, "\n")
	rs, err := ParseReleases(strings.NewReader(in))
	require.NoError(t, err)
	var got []string
	for _, r := range rs {
		got = append(got, r.Version+" "+r.Date)
	}
	assert.Equal(t, []string{
		"v0.1.10 2026-12-10T08:00:00Z",
		"v0.1.9 2026-12-09T08:00:00Z",
		"v0.1.4 2026-12-03T08:00:00Z",
		"v0.1.3 2026-12-03T08:00:00Z",
		"v0.1.2 2026-12-02T08:00:00Z",
		"v0.1.1 2026-12-05T08:00:00Z",
	}, got, "release tags only, newest version first, times in UTC")

	_, err = ParseReleases(strings.NewReader("v0.1.1 2026-12-05T08:00:00Z\nv0.1.1 2026-12-06T08:00:00Z\n"))
	assert.ErrorContains(t, err, "listed twice")
	_, err = ParseReleases(strings.NewReader("v0.1.1 yesterday\n"))
	assert.ErrorContains(t, err, "not RFC 3339")
	_, err = ParseReleases(strings.NewReader("v0.1.1\n"))
	assert.ErrorContains(t, err, "not RFC 3339")
}

const changelogDoc = "# Changelog\n\nIntro.\n\n## Unreleased\n\n- Pending.\n\n## v1.2.0 (2026-12-18)\n\n### Added\n\n- Two.\n\n" +
	"## [v1.1.0](https://example.com/v1.1.0)\n\n- One.\n\n## v1.0.0\n\n- Zero.\n"

func releaseTree(t *testing.T) string {
	t.Helper()
	files := map[string]string{"notes/CHANGES.md": changelogDoc}
	for k, v := range corpus {
		files[k] = v
	}
	return writeTree(t, files)
}

func TestBuildRecordsTheRelease(t *testing.T) {
	out := filepath.Join(t.TempDir(), "pack")
	rs := []Release{{Version: "v1.1.0", Date: "2026-12-10T00:00:00Z"}, {Version: "v1.2.0", Date: "2026-12-18T00:00:00Z"}}
	_, err := Build(BuildOptions{
		In: releaseTree(t), Out: out, Name: "arch", Version: "v1.2.0",
		Revision: "0123456789abcdef0123456789abcdef01234567", Changelog: "notes/CHANGES.md", Releases: rs,
	})
	require.NoError(t, err)
	p, err := Load(out, LoadOptions{})
	require.NoError(t, err)
	m := p.Manifest
	assert.Equal(t, "arch", m.Name)
	assert.Equal(t, "v1.2.0", m.Version)
	assert.Equal(t, "0123456789abcdef0123456789abcdef01234567", m.Revision)
	assert.Equal(t, "notes/CHANGES.md", m.Changelog)
	assert.Equal(t, "v1.2.0", m.Releases[0].Version, "sorted newest first by Build")
	assert.Equal(t, "v1.1.0", rs[0].Version, "the caller's slice is not reordered")

	route, data, entries, ok := p.Changelog()
	require.True(t, ok)
	assert.Equal(t, "notes/CHANGES.md", route)
	var heads []string
	for _, e := range entries {
		v := ""
		if e.Versioned {
			v = e.Version.String()
		}
		heads = append(heads, e.Heading+"="+v)
	}
	assert.Equal(t, []string{"Unreleased=", "v1.2.0 (2026-12-18)=v1.2.0", "v1.1.0=v1.1.0", "v1.0.0=v1.0.0"}, heads)
	// A part runs to the next "## ", its "###" subsections included.
	assert.Equal(t, "## v1.2.0 (2026-12-18)\n\n### Added\n\n- Two.\n\n", string(data[entries[1].Start:entries[1].End]))
	assert.Equal(t, len(data), entries[3].End)
}

func TestChangelogDefaultsToTheTopLevelOne(t *testing.T) {
	files := map[string]string{"CHANGELOG.md": changelogDoc}
	for k, v := range corpus {
		files[k] = v
	}
	out := filepath.Join(t.TempDir(), "pack")
	_, err := Build(BuildOptions{In: writeTree(t, files), Out: out})
	require.NoError(t, err)
	p, err := Load(out, LoadOptions{})
	require.NoError(t, err)
	assert.Empty(t, p.Manifest.Changelog)
	route, _, entries, ok := p.Changelog()
	assert.True(t, ok)
	assert.Equal(t, ChangelogRoute, route)
	assert.Len(t, entries, 4)

	p2, err := Load(mustBuild(t), LoadOptions{})
	require.NoError(t, err)
	_, _, _, ok = p2.Changelog()
	assert.False(t, ok, "no changelog named and none at the top")
}

func mustBuild(t *testing.T) string {
	t.Helper()
	out, _ := buildCorpus(t)
	return out
}

func TestBuildRefusesABadRelease(t *testing.T) {
	in := releaseTree(t)
	for want, opt := range map[string]BuildOptions{
		"name":                          {Name: "no spaces"},
		"version \"1.2.0\"":             {Version: "1.2.0"},
		"revision":                      {Revision: "XYZ"},
		"is not a document of the pack": {Changelog: "missing.md"},
		"changelog: route":              {Changelog: "../x.md"},
		"date":                          {Releases: []Release{{Version: "v1.0.0", Date: "soon"}}},
		"not vMAJOR":                    {Releases: []Release{{Version: "1.0.0", Date: "2026-12-18T00:00:00Z"}}},
		"descending":                    {Releases: []Release{{Version: "v1.0.0", Date: "2026-12-18T00:00:00Z"}, {Version: "v1.0.0", Date: "2026-12-18T00:00:00Z"}}},
	} {
		opt.In, opt.Out = in, filepath.Join(t.TempDir(), "o")
		_, err := Build(opt)
		assert.ErrorContains(t, err, want, want)
	}
}

// A pack whose manifest was edited after the build is held to the same rules
// when it is loaded.
func TestLoadRefusesABadRelease(t *testing.T) {
	out, _ := buildCorpus(t)
	path := filepath.Join(out, ManifestName)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(raw, &m))
	m["version"] = "latest"
	raw, err = json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0o644))
	_, err = Load(out, LoadOptions{})
	assert.ErrorContains(t, err, `version "latest" is not vMAJOR.MINOR.PATCH`)
}
