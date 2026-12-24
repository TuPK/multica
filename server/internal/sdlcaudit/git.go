package sdlcaudit

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// git runs a read-only git command on a repository the audit does not own: no hooks, no
// file-system monitor, no filters and no lock files of that repository.
func git(repo string, env []string, args ...string) (string, error) {
	base := []string{"--no-optional-locks", "-C", repo, "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.autocrlf=false",
		"-c", "core.symlinks=false", "-c", "core.quotePath=false", "-c", "filter.lfs.smudge=", "-c", "filter.lfs.process=", "-c", "filter.lfs.required=false"}
	cmd := exec.Command("git", append(base, args...)...)
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), env...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(errOut.String()))
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func isGit(path string) bool {
	_, err := git(path, nil, "rev-parse", "--git-dir")
	return err == nil
}

// resolve returns the commit of a ref, trying the usual spellings of a version tag.
func resolve(repo, ref string) (string, bool) {
	if ref == "" || strings.HasPrefix(ref, "-") {
		return "", false
	}
	for _, r := range []string{ref, "v" + ref, strings.TrimPrefix(ref, "v"), "origin/" + ref} {
		if sha, err := git(repo, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", r+"^{commit}"); err == nil {
			return sha, true
		}
	}
	return "", false
}

// defaultBranch prefers the branch the remote calls its default over the one checked out.
func defaultBranch(repo string) string {
	if ref, err := git(repo, nil, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if _, ok := resolve(repo, strings.TrimPrefix(ref, "origin/")); ok {
			return strings.TrimPrefix(ref, "origin/")
		}
		return ref
	}
	return "HEAD"
}

// exportTree writes the files of a commit to dst through an index of its own.
func exportTree(repo, sha, dst string) error {
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "audit-index")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	if _, err := git(repo, env, "read-tree", sha); err != nil {
		return err
	}
	abs, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	top, err := git(repo, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		top = repo // a bare repository
	}
	_, err = git(top, env, "checkout-index", "--all", "--force", "--prefix="+abs+"/")
	return err
}

// changedPaths lists what git status reports, so a later call can tell what is new.
func changedPaths(repo string) []string {
	out, err := git(repo, nil, "status", "--porcelain", "--untracked-files=all")
	if err != nil || out == "" {
		return nil
	}
	var paths []string
	for line := range strings.SplitSeq(out, "\n") {
		if len(line) > 3 {
			paths = append(paths, line[3:])
		}
	}
	return paths
}

// copyTree copies regular files and returns one hash over their names and contents.
func copyTree(src, dst string) (string, error) {
	type entry struct{ rel, sum string }
	var entries []entry
	inside, err := filepath.Abs(dst)
	if err != nil {
		return "", err
	}
	err = filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if abs, _ := filepath.Abs(p); abs == inside {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if e.IsDir() {
			if e.Name() == ".git" || e.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if !e.Type().IsRegular() {
			return nil
		}
		sum, err := copyFile(p, filepath.Join(dst, rel))
		entries = append(entries, entry{filepath.ToSlash(rel), sum})
		return err
	})
	if err != nil {
		return "", err
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.rel, b.rel) })
	h := sha256.New()
	for _, e := range entries {
		fmt.Fprintf(h, "%s\x00%s\n", e.rel, e.sum)
	}
	return "dir:" + hex.EncodeToString(h.Sum(nil))[:40], nil
}

func copyFile(src, dst string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	out, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), in); err != nil {
		out.Close()
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), out.Close()
}

func fileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
