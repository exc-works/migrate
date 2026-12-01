package testssh

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// GitRemote serves only git-upload-pack for example/demo.git. OpenSSH connects
// over loopback using an isolated config and disposable client and host keys.
type GitRemote struct {
	Repo       string
	Uploads    atomic.Int32
	KnownHosts string
	KeyFile    string
}

func Git(t testing.TB, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture git %s: %v %s", args[0], err, out)
	}
	return strings.TrimSpace(string(out))
}

func NewGitRemote(t *testing.T) *GitRemote {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("OpenSSH fixture uses a POSIX wrapper and Unix agent socket")
	}
	realSSH, err := exec.LookPath("ssh")
	if err != nil {
		t.Fatal(err)
	}
	nc, err := exec.LookPath("nc")
	if err != nil {
		t.Skip("local SSH fixture needs netcat")
	}
	dir := t.TempDir()
	g := &GitRemote{Repo: filepath.Join(dir, "demo.git"), KeyFile: filepath.Join(dir, "deploy key")}
	Git(t, dir, "init", "--bare", "--template=", g.Repo)
	server := New(t)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	server.Config.PasswordCallback = nil
	server.Config.PublicKeyCallback = func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if meta.User() == "git" && bytes.Equal(auth.Marshal(), key.Marshal()) {
			return nil, nil
		}
		return nil, errors.New("unknown fixture identity")
	}
	block, err := ssh.MarshalPrivateKey(priv, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(g.KeyFile, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	// Short socket paths also fit platforms with a small sockaddr_un.
	sockDir, err := os.MkdirTemp("", "migr-agent-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "a")
	listener, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ring := agent.NewKeyring()
	if err := ring.Add(agent.AddedKey{PrivateKey: priv}); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _ = agent.ServeAgent(ring, c) }()
		}
	}()
	t.Cleanup(func() { listener.Close() })
	g.KnownHosts = server.KnownHosts
	host, port, _ := net.SplitHostPort(server.Address)
	known, err := os.ReadFile(g.KnownHosts)
	if err != nil {
		t.Fatal(err)
	}
	_, keys, _ := strings.Cut(string(known), " ")
	if err := os.WriteFile(g.KnownHosts, []byte("git-fixture "+keys), 0600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "ssh_config")
	settings := fmt.Sprintf("Host github.com github-work\n  IdentitiesOnly yes\n  IdentityAgent none\n  IdentityFile %q\nHost github-agent\n  IdentityFile none\n  IdentityAgent %q\nHost github.com github-work github-agent\n  HostName github.com\n  Port %s\n  HostKeyAlias git-fixture\n  UserKnownHostsFile %q\n  GlobalKnownHostsFile none\n  ProxyCommand %s %s %%p\n", g.KeyFile, sock, port, g.KnownHosts, nc, host)
	if err := os.WriteFile(config, []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	wrapper := "#!" + filepath.Join(string(os.PathSeparator), "bin", "sh") + "\nexec " + quote(realSSH) + " -F " + quote(config) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out, err := exec.Command("ssh", "-G", "git@github-work").CombinedOutput(); err != nil {
		if strings.Contains(string(out), "No user exists for uid") {
			t.Skip("OpenSSH cannot resolve the test runner account")
		}
		t.Fatalf("fixture config: %s %v", out, err)
	}
	server.Session = g.serve
	server.Serve()
	return g
}

func (g *GitRemote) serve(ch ssh.NewChannel) {
	stream, requests, err := ch.Accept()
	if err != nil {
		return
	}
	defer stream.Close()
	for req := range requests {
		var command struct{ Command string }
		if req.Type != "exec" || ssh.Unmarshal(req.Payload, &command) != nil || command.Command != "git-upload-pack 'example/demo.git'" {
			_ = req.Reply(false, nil)
			continue
		}
		_ = req.Reply(true, nil)
		g.Uploads.Add(1)
		cmd := exec.Command("git", "upload-pack", g.Repo)
		cmd.Stdout = stream
		cmd.Stderr = stream.Stderr()
		input, err := cmd.StdinPipe()
		if err != nil {
			return
		}
		go func() { _, _ = io.Copy(input, stream); input.Close() }()
		var status uint32
		if err := cmd.Run(); err != nil {
			status = 1
		}
		_, _ = stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
		return
	}
}
