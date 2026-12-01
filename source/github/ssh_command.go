package github

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/exc-works/migrate/internal/process"
)

type gitSession struct {
	dir string
	git string
	ssh string
	env []string
}

// OpenSSH reads the account's own configuration. Git gets an isolated config
// and a fixed SSH command, independent of repository and caller Git settings.
var sshFlags = []string{"-oBatchMode=yes", "-oStrictHostKeyChecking=yes", "-oForwardAgent=no"}

func newGitSession(dir string) (*gitSession, error) {
	git, err := exec.LookPath("git")
	if err != nil {
		return nil, errors.New("GitHub SSH source requires git on PATH")
	}
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		return nil, errors.New("GitHub SSH source requires OpenSSH on PATH")
	}
	var env []string
	for _, key := range []string{"PATH", "HOME", "USERPROFILE", "HOMEDRIVE", "HOMEPATH", "SYSTEMROOT", "WINDIR", "TMPDIR", "TMP", "TEMP", "SSH_AUTH_SOCK", "XDG_RUNTIME_DIR", "LOCALAPPDATA", "APPDATA", "USER", "LOGNAME"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	// Git interprets GIT_SSH_COMMAND using sh, including in Git for Windows.
	quotedSSH := "'" + strings.ReplaceAll(filepath.ToSlash(ssh), "'", "'\\''") + "'"
	env = append(env, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_ALLOW_PROTOCOL=ssh", "GIT_TERMINAL_PROMPT=0", "GIT_SSH_VARIANT=ssh",
		"GIT_SSH_COMMAND="+quotedSSH+" "+strings.Join(sshFlags, " "))
	return &gitSession{
		dir: dir,
		git: git,
		ssh: ssh,
		env: env,
	}, nil
}

type diagnostic struct{ data bytes.Buffer }

func (d *diagnostic) Write(p []byte) (int, error) {
	const limit = 8192
	n := len(p)
	_, _ = d.data.Write(p[:min(n, limit-d.data.Len())])
	return n, nil
}

func (s *gitSession) run(ctx context.Context, program string, args []string, input io.Reader, read func(io.Reader) error, failure string) error {
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(child, program, args...)
	cmd.Dir = s.dir
	cmd.Env = s.env
	cmd.Stdin = input
	var stderr diagnostic
	cmd.Stderr = &stderr
	process.Configure(cmd, 2*time.Second)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return errors.New(failure)
	}
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New(failure)
	}
	readErr := read(stdout)
	if readErr != nil {
		cancel()
	}
	_ = stdout.Close()
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if waitErr != nil && (readErr == nil || errors.Is(readErr, io.EOF)) {
		switch {
		case strings.Contains(stderr.data.String(), "Host key verification failed"), strings.Contains(stderr.data.String(), "REMOTE HOST IDENTIFICATION HAS CHANGED"):
			return errors.New("GitHub SSH host key verification failed; check known_hosts")
		case strings.Contains(stderr.data.String(), "Permission denied (publickey"):
			return errors.New("GitHub SSH public key authentication failed")
		default:
			return errors.New(failure)
		}
	}
	return readErr
}

func (s *gitSession) output(ctx context.Context, program, failure string, args ...string) (string, error) {
	const limit = 1 << 20
	var data []byte
	err := s.run(ctx, program, args, nil, func(r io.Reader) error {
		var err error
		data, err = io.ReadAll(io.LimitReader(r, limit+1))
		if len(data) > limit {
			return errors.New("oversized GitHub SSH command response")
		}
		return err
	}, failure)
	return strings.TrimSpace(string(data)), err
}

func (s *gitSession) checkHost(ctx context.Context, host string) error {
	args := append([]string{"-G"}, sshFlags...)
	config, err := s.output(ctx, s.ssh, "unable to read OpenSSH configuration", append(args, "git@"+host)...)
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(config, "\n") {
		if value, ok := strings.CutPrefix(line, "hostname "); ok {
			if strings.EqualFold(value, "github.com") || strings.EqualFold(value, "ssh.github.com") {
				return nil
			}
			break
		}
	}
	return errors.New("GitHub SSH host must resolve to github.com or ssh.github.com in OpenSSH configuration")
}

func (s *gitSession) fetch(ctx context.Context, remote, ref string) (string, error) {
	if _, err := s.output(ctx, s.git, "unable to initialize temporary Git repository", "init", "--bare", "--template=", "."); err != nil {
		return "", err
	}
	expected := strings.ToLower(ref)
	if validSHA(ref) {
		ref = expected
	} else {
		refs := []string{"refs/heads/" + ref, "refs/tags/" + ref}
		if strings.HasPrefix(ref, "refs/") {
			if !strings.HasPrefix(ref, "refs/heads/") && !strings.HasPrefix(ref, "refs/tags/") {
				return "", errors.New("unsupported GitHub SSH ref namespace")
			}
			refs = []string{ref}
		}
		if strings.HasPrefix(ref, "-") || ref == "@" {
			return "", errors.New("invalid GitHub SSH ref")
		}
		if _, err := s.output(ctx, s.git, "invalid GitHub SSH ref", "check-ref-format", refs[0]); err != nil {
			return "", err
		}
		lines, err := s.output(ctx, s.git, "unable to read GitHub SSH repository; check repository and read permission", append([]string{"ls-remote", "--refs", remote}, refs...)...)
		if err != nil {
			return "", err
		}
		expected = ""
		for line := range strings.SplitSeq(lines, "\n") {
			oid, name, ok := strings.Cut(line, "\t")
			if !ok || (name != refs[0] && name != refs[len(refs)-1]) {
				continue
			}
			if !validSHA(oid) {
				return "", errors.New("invalid GitHub SSH ref response")
			}
			if expected != "" {
				return "", errors.New("ambiguous GitHub SSH ref; use refs/heads/ or refs/tags/")
			}
			expected, ref = oid, name
		}
		if expected == "" {
			return "", errors.New("GitHub SSH ref not found")
		}
	}
	if _, err := s.output(ctx, s.git, "unable to fetch GitHub SSH ref; check repository, ref and read permission", "fetch", "--depth=1", "--no-tags", "--no-recurse-submodules", remote, ref); err != nil {
		return "", err
	}
	oid, err := s.output(ctx, s.git, "invalid fetched GitHub ref", "rev-parse", "--verify", "FETCH_HEAD")
	if err != nil {
		return "", err
	}
	if oid != expected {
		return "", errors.New("GitHub SSH ref changed during fetch; retry")
	}
	commit, err := s.output(ctx, s.git, "GitHub SSH ref does not point to a commit", "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if err == nil && !validSHA(commit) {
		return "", errors.New("invalid GitHub SSH commit")
	}
	return commit, err
}
