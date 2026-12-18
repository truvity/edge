package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/truvity/edge/v4/internal/docspack"
)

func runCmd(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = run(args, &out, &errb, func(k string) string { return env[k] })
	return code, out.String(), errb.String()
}

func TestPackWritesAPackAReaderAccepts(t *testing.T) {
	in := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(in, "a.md"), []byte("# A\n\nhello world\n"), 0o644))
	out := filepath.Join(t.TempDir(), "pack")

	code, stdout, stderr := runCmd(t, map[string]string{"SOURCE_DATE_EPOCH": "1700000000"}, "pack", "--in", in, "--out", out, "--title", "Example Docs")
	require.Equal(t, 0, code, stderr)
	assert.Contains(t, stdout, "packed 1 documents")
	assert.Contains(t, stdout, "version 1")

	p, err := docspack.Load(out, docspack.LoadOptions{})
	require.NoError(t, err)
	assert.Equal(t, "Example Docs", p.Manifest.Title)
	assert.Equal(t, "2023-11-14T22:13:20Z", p.Manifest.CreatedAt)

	// A second run into the same directory is refused: no stale files.
	code, _, stderr = runCmd(t, nil, "pack", "--in", in, "--out", out)
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "not empty")
}

func TestPackRefusals(t *testing.T) {
	for name, args := range map[string][]string{
		"no flags":    {"pack"},
		"no out":      {"pack", "--in", "x"},
		"extra":       {"pack", "--in", "x", "--out", "y", "z"},
		"unknown":     {"pack", "--in", "x", "--out", "y", "--nope"},
		"bad command": {"frobnicate"},
		"nothing":     {},
	} {
		t.Run(name, func(t *testing.T) {
			code, _, _ := runCmd(t, nil, args...)
			assert.Equal(t, 2, code)
		})
	}
	code, _, stderr := runCmd(t, map[string]string{"SOURCE_DATE_EPOCH": "yesterday"}, "pack", "--in", t.TempDir(), "--out", filepath.Join(t.TempDir(), "o"))
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "SOURCE_DATE_EPOCH")

	code, _, stderr = runCmd(t, nil, "pack", "--in", t.TempDir(), "--out", filepath.Join(t.TempDir(), "o"))
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "no Markdown files")
}

func TestServeRefusesBadConfiguration(t *testing.T) {
	code, _, stderr := runCmd(t, nil, "serve")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "invalid configuration")
}

func TestVersion(t *testing.T) {
	code, stdout, _ := runCmd(t, nil, "version")
	assert.Equal(t, 0, code)
	assert.Equal(t, "dev\n", stdout)
}

// The release flags, as a documentation repository's release build passes
// them: the tag, the commit, the changelog and the tags' times from git.
func TestPackRecordsTheRelease(t *testing.T) {
	in := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(in, "a.md"), []byte("# A\n\nhello\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(in, "CHANGELOG.md"), []byte("# Changelog\n\n## v0.1.2\n\n- two\n\n## v0.1.1\n\n- one\n"), 0o644))
	rel := filepath.Join(t.TempDir(), "releases")
	require.NoError(t, os.WriteFile(rel, []byte("v0.1.1 2026-12-01T10:00:00+01:00\nv0.1.2 2026-12-02T09:00:00Z\nnot-a-release 2026-01-01T00:00:00Z\n"), 0o644))
	out := filepath.Join(t.TempDir(), "pack")

	code, _, stderr := runCmd(t, nil, "pack", "--in", in, "--out", out, "--name", "arch", "--version", "v0.1.2",
		"--revision", "0123456789abcdef0123456789abcdef01234567", "--changelog", "CHANGELOG.md", "--releases", rel)
	require.Equal(t, 0, code, stderr)
	p, err := docspack.Load(out, docspack.LoadOptions{})
	require.NoError(t, err)
	m := p.Manifest
	assert.Equal(t, "arch", m.Name)
	assert.Equal(t, "v0.1.2", m.Version)
	assert.Equal(t, "CHANGELOG.md", m.Changelog)
	assert.Equal(t, []docspack.Release{{Version: "v0.1.2", Date: "2026-12-02T09:00:00Z"}, {Version: "v0.1.1", Date: "2026-12-01T09:00:00Z"}}, m.Releases)

	for name, c := range map[string]struct {
		args []string
		code int
		want string
	}{
		"bad version":     {[]string{"--version", "latest"}, 1, "version"},
		"missing file":    {[]string{"--releases", filepath.Join(t.TempDir(), "nope")}, 2, "releases"},
		"missing log":     {[]string{"--changelog", "NOPE.md"}, 1, "not a document of the pack"},
		"bad release day": {[]string{"--releases", writeFile(t, "v0.1.1 someday\n")}, 2, "not RFC 3339"},
	} {
		args := append([]string{"pack", "--in", in, "--out", filepath.Join(t.TempDir(), "o")}, c.args...)
		code, _, stderr := runCmd(t, nil, args...)
		assert.Equal(t, c.code, code, name)
		assert.Contains(t, stderr, c.want, name)
	}
}

func writeFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f")
	require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	return p
}
