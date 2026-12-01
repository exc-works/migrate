package github

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/exc-works/migrate/internal/testssh"
)

func TestOpenSSH(t *testing.T) {
	remote := testssh.NewGitRemote(t)
	dir := t.TempDir()
	git := func(args ...string) string { return testssh.Git(t, dir, args...) }
	git("init", "-q", "-b", "release", "--template=")
	git("config", "user.name", "fixture")
	git("config", "user.email", "fixture@example.invalid")
	if err := os.MkdirAll(filepath.Join(dir, "db", "lib"), 0700); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{"db/V1__init.sql": "SELECT 1;", "db/lib/helper.js": "export const v=1", "db/.gitattributes": "V1__init.sql export-ignore\n", "other.sql": "unrelated"} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", ".")
	git("commit", "-qm", "migration")
	commit := git("rev-parse", "HEAD")
	git("tag", "v1")
	git("tag", "-am", "annotated", "v2")
	git("branch", "feature/db")
	git("tag", "release")
	git("push", remote.Repo, "--all")
	git("push", remote.Repo, "--tags")
	t.Setenv("GIT_SSH_COMMAND", "false")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.sshCommand")
	t.Setenv("GIT_CONFIG_VALUE_0", "false")
	loc := Location{Owner: "example", Repo: "demo", Directory: "db"}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Cleanup(func() {
		left, err := os.ReadDir(tmp)
		if err != nil || len(left) != 0 {
			t.Errorf("temporary repositories left behind: %v, %v", left, err)
		}
	})
	for _, tc := range []struct {
		host, ref string
		calls     int32
	}{
		{"", "refs/heads/release", 2}, {"github-work", "v1", 2}, {"github-agent", "v2", 2}, {"github-work", commit, 1}, {"github-work", "feature/db", 2},
	} {
		loc.Ref = tc.ref
		before := remote.Uploads.Load()
		src, err := OpenSSH(t.Context(), loc, SSHOptions{Host: tc.host})
		if err != nil {
			t.Fatalf("%s %s: %v", tc.host, tc.ref, err)
		}
		for path, want := range map[string]string{"V1__init.sql": "SELECT 1;", "lib/helper.js": "export const v=1"} {
			got, err := fs.ReadFile(src.FS, path)
			if err != nil || string(got) != want {
				t.Fatalf("%s: %q, %v", path, got, err)
			}
		}
		if _, err := fs.Stat(src.FS, "other.sql"); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("unrelated file %v", err)
		}
		if n := remote.Uploads.Load() - before; n != tc.calls {
			t.Fatalf("%s: %d SSH sessions", tc.ref, n)
		}
	}
	check := func(loc Location, host, want string) {
		t.Helper()
		_, err := OpenSSH(t.Context(), loc, SSHOptions{Host: host})
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), dir) {
			t.Fatalf("want %s, got %v", want, err)
		}
	}
	loc.Ref = "release"
	check(loc, "github-work", "ambiguous")
	loc.Ref = "refs/heads/release"
	for _, host := range []string{"-bad", "bad host"} {
		check(loc, host, "invalid GitHub SSH host")
	}
	check(loc, "example.invalid", "must resolve")
	bad := loc
	bad.Ref = "release:other"
	check(bad, "github-work", "invalid GitHub SSH ref")
	bad = loc
	bad.MaxEntries = 1
	check(bad, "github-work", "entries")
	bad = loc
	bad.MaxTotalBytes = 1
	check(bad, "github-work", "total bytes")
	bad = loc
	bad.Directory = "absent"
	check(bad, "github-work", "directory not found")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := OpenSSH(ctx, loc, SSHOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := os.Symlink("V1__init.sql", filepath.Join(dir, "db", "linked")); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-qm", "link")
	git("push", remote.Repo, "refs/heads/release")
	check(loc, "github-work", "entry type")
	t.Run("ref moves between lookup and fetch", func(t *testing.T) {
		// Move the server's branch after the advertisement but before fetch.
		tool, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		git("push", remote.Repo, commit+":refs/heads/moving")
		bin := t.TempDir()
		quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }
		script := "#!" + filepath.Join(string(os.PathSeparator), "bin", "sh") + "\nif [ \"$1\" = fetch ]; then " + quote(tool) + " --git-dir=" + quote(remote.Repo) + " update-ref refs/heads/moving " + git("rev-parse", "HEAD") + " || exit 1; fi\nexec " + quote(tool) + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		moving := loc
		moving.Ref = "moving"
		_, err = OpenSSH(t.Context(), moving, SSHOptions{Host: "github-work"})
		if err == nil || !strings.Contains(err.Error(), "changed during fetch") {
			t.Fatalf("moving branch: %v", err)
		}
	})
	if err := os.Remove(remote.KeyFile); err != nil {
		t.Fatal(err)
	}
	check(loc, "github-work", "authentication failed")
	if err := os.WriteFile(remote.KnownHosts, nil, 0600); err != nil {
		t.Fatal(err)
	}
	check(loc, "github-agent", "host key verification failed")
}

func TestSSHCommandCancellation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX command fixture")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	s, err := newGitSession(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err = s.run(ctx, sh, []string{"-c", "echo ready; sleep 30 & wait"}, nil, func(out io.Reader) error {
		r := bufio.NewReader(out)
		if _, err := r.ReadString('\n'); err != nil {
			return err
		}
		cancel()
		_, err := io.Copy(io.Discard, r)
		return err
	}, "command failed")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled subprocess: %v", err)
	}
}

func TestOpenSSHMissingGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := OpenSSH(t.Context(), Location{Owner: "example", Repo: "demo", Directory: "db", Ref: "main"}, SSHOptions{})
	if err == nil || !strings.Contains(err.Error(), "requires git") {
		t.Fatal(err)
	}
}
