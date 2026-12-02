package testutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testMarker = ".delegora-tempdir-test-marker"

func TestHasAncestorMarker(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, testMarker), 0o755); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if !hasAncestorMarker(nested, testMarker) || !hasAncestorMarker(root, testMarker) {
		t.Fatal("a directory under a marker, and the marker's own directory, must report it")
	}
	if hasAncestorMarker(nested, ".delegora-no-such-marker") {
		t.Fatal("an absent marker reported as present")
	}
}

func TestIsolateTempDirMovesATempDirInsideARepository(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, testMarker), 0o755); err != nil {
		t.Fatal(err)
	}
	dirty := filepath.Join(repo, "tmp")
	clean := t.TempDir() // no marker above it: the marker name is unique to this test
	if err := os.MkdirAll(dirty, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", dirty)
	t.Setenv("TMP", dirty)
	t.Setenv("TEMP", dirty)

	// The first candidate is inside the marker too, so it is skipped.
	cleanup, err := isolateTempDir("isolated-", testMarker, []string{dirty, clean})
	if err != nil {
		t.Fatal(err)
	}
	moved := os.TempDir()
	if !strings.HasPrefix(moved, clean) || hasAncestorMarker(moved, testMarker) {
		t.Fatalf("temp dir = %q, want a directory under %q with no marker above it", moved, clean)
	}
	cleanup()
	if _, err := os.Stat(moved); !os.IsNotExist(err) {
		t.Fatalf("cleanup left %q behind", moved)
	}
}

func TestIsolateTempDirLeavesACleanTempDirAlone(t *testing.T) {
	clean := t.TempDir()
	t.Setenv("TMPDIR", clean)
	t.Setenv("TMP", clean)
	t.Setenv("TEMP", clean)
	cleanup, err := isolateTempDir("isolated-", testMarker, []string{t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if os.TempDir() != clean {
		t.Fatalf("temp dir changed to %q", os.TempDir())
	}
}

func TestIsolateTempDirWithNoCleanCandidateChangesNothing(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, testMarker), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", repo)
	t.Setenv("TMP", repo)
	t.Setenv("TEMP", repo)
	cleanup, err := isolateTempDir("isolated-", testMarker, []string{repo})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if os.TempDir() != repo {
		t.Fatalf("temp dir changed to %q with no clean candidate", os.TempDir())
	}
}
