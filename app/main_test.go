package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coder/acp-go-sdk"
)

// The test binary stands in for the CLI and for the agent it starts, so the
// tests cover real processes, exit codes and working directories.
func TestMain(m *testing.M) {
	switch os.Getenv("GH_MIGRATE_TEST_ROLE") {
	case "cli":
		main()
		os.Exit(0)
	case "agent":
		conn := &fakeAgent{}
		conn.AgentSideConnection = acp.NewAgentSideConnection(conn, os.Stdout, os.Stdin)
		<-conn.Done()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeAgent writes the prompt it received into its session directory.
type fakeAgent struct {
	*acp.AgentSideConnection
	cwd string
}

func (a *fakeAgent) Authenticate(context.Context, acp.AuthenticateRequest) (acp.AuthenticateResponse, error) {
	return acp.AuthenticateResponse{}, nil
}

func (a *fakeAgent) Initialize(context.Context, acp.InitializeRequest) (acp.InitializeResponse, error) {
	return acp.InitializeResponse{ProtocolVersion: acp.ProtocolVersionNumber}, nil
}
func (a *fakeAgent) Cancel(context.Context, acp.CancelNotification) error { return nil }
func (a *fakeAgent) NewSession(_ context.Context, p acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	if !filepath.IsAbs(p.Cwd) {
		return acp.NewSessionResponse{}, errors.New("session cwd is not absolute")
	}
	a.cwd = p.Cwd
	return acp.NewSessionResponse{SessionId: "test-session"}, nil
}

func (a *fakeAgent) Prompt(ctx context.Context, p acp.PromptRequest) (acp.PromptResponse, error) {
	if err := os.WriteFile(filepath.Join(a.cwd, "result"), []byte(p.Prompt[0].Text.Text), 0o644); err != nil {
		return acp.PromptResponse{}, err
	}
	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
}

func (a *fakeAgent) SetSessionMode(context.Context, acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	return acp.SetSessionModeResponse{}, nil
}

const fakeGH = `#!/bin/sh
case "$1 $2" in
"repo clone") exec git clone -q "$FIXTURE/remotes/$3" "$4" ;;
"repo view") echo main ;;
"pr create")
	while [ $# -gt 0 ]; do
		case "$1" in --repo) repo=$2 ;; --base) base=$2 ;; esac
		shift
	done
	case "$repo" in */no-pr) echo "pull request refused" >&2; exit 1 ;; esac
	mkdir -p "$FIXTURE/prs/$repo"
	echo "$base $(git remote get-url origin)" >"$FIXTURE/prs/$repo/created"
	echo "https://example.invalid/$repo/pull/1" ;;
*) exit 2 ;;
esac
`

type fixture struct {
	t    *testing.T
	root string
	cwd  string
	env  []string
}

func newFixture(t *testing.T, repos ...string) *fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, root: root, cwd: filepath.Join(root, "cwd")}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f.write("bin/gh", fakeGH)
	f.write("bin/npx", fmt.Sprintf("#!/bin/sh\nGH_MIGRATE_TEST_ROLE=agent exec '%s'\n", self))
	f.write("gitconfig", "[user]\n\tname = test\n\temail = test@example.invalid\n[init]\n\tdefaultBranch = main\n")
	f.write("cwd/keep", "")
	f.write("home/keep", "")
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") && !strings.HasPrefix(kv, "GH_") {
			f.env = append(f.env, kv)
		}
	}
	f.env = append(f.env, "GH_MIGRATE_TEST_ROLE=cli", "FIXTURE="+root, "HOME="+filepath.Join(root, "home"),
		"PATH="+filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GIT_CONFIG_GLOBAL="+filepath.Join(root, "gitconfig"), "GIT_CONFIG_NOSYSTEM=1")
	for _, repo := range repos {
		seed := "seed/" + repo
		f.write(seed+"/name", repo)
		f.write(seed+"/prompt.md", "---\ndescription: test\n---\nprompt from "+repo)
		f.write(seed+"/template.md", "template from "+repo)
		f.git(seed, "init", "-q")
		f.git(seed, "add", "-A")
		f.git(seed, "commit", "-q", "-m", "seed")
		f.git(".", "clone", "-q", "--bare", seed, "remotes/"+repo)
	}
	return f
}

func (f *fixture) write(name, content string) {
	f.t.Helper()
	path := filepath.Join(f.root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) git(dir string, args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = filepath.Join(f.root, dir), f.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *fixture) run(args ...string) (string, int) {
	f.t.Helper()
	self, _ := os.Executable()
	cmd := exec.Command(self, args...)
	cmd.Dir, cmd.Env = f.cwd, f.env
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		f.t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

// branch returns the only migration branch of repo.
func (f *fixture) branch(repo string) string {
	f.t.Helper()
	ref := f.git("remotes/"+repo, "for-each-ref", "--format=%(refname)", "refs/heads/gh-migrate-*")
	if ref == "" || strings.Contains(ref, "\n") {
		f.t.Fatalf("%s: want one migration branch, got %q", repo, ref)
	}
	return ref
}

// pushed returns the result file from the only migration branch of repo.
func (f *fixture) pushed(repo string) string {
	f.t.Helper()
	return f.git("remotes/"+repo, "show", f.branch(repo)+":result")
}

func (f *fixture) checkPR(repo string) {
	f.t.Helper()
	got, err := os.ReadFile(filepath.Join(f.root, "prs", repo, "created"))
	want := "main " + filepath.Join(f.root, "remotes", repo) + "\n"
	if err != nil || string(got) != want {
		f.t.Errorf("%s: PR = %q (%v), want %q", repo, got, err, want)
	}
}

func repoNames() []string {
	var repos []string
	for i := range 8 {
		repos = append(repos, fmt.Sprintf("owner/repo%d", i))
	}
	return repos
}

func TestExecParallel(t *testing.T) {
	const command = `cat name > result; basename "$PWD" >> result`
	for _, tc := range []struct{ name, workPath, command string }{
		{"default work path", "", command},
		{"relative work path", "work", command},
		{"relative script", "work", "migrate.sh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repos := repoNames()
			f := newFixture(t, repos...)
			f.write("cwd/migrate.sh", command)
			args := []string{"exec", tc.command, "--repo", strings.Join(repos, ",")}
			clones := filepath.Join(f.root, "home", ".gh-migrate")
			if tc.workPath != "" {
				args = append(args, "--workpath", tc.workPath)
				clones = filepath.Join(f.cwd, tc.workPath)
			}
			if out, code := f.run(args...); code != 0 {
				t.Fatalf("exit %d\n%s", code, out)
			}
			for _, repo := range repos {
				if got, want := f.pushed(repo), repo+filepath.Base(repo); got != want {
					t.Errorf("%s: result = %q, want %q", repo, got, want)
				}
				f.checkPR(repo)
				if _, err := os.Stat(filepath.Join(clones, repo, "result")); err != nil {
					t.Error(err)
				}
			}
		})
	}
}

// Relative prompt and template paths name files inside each clone.
func TestPromptParallel(t *testing.T) {
	t.Parallel()
	repos := repoNames()
	f := newFixture(t, repos...)
	out, code := f.run("prompt", "--prompt-file", "prompt.md", "--template", "template.md",
		"--workpath", "work", "--repo", strings.Join(repos, ","))
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	for _, repo := range repos {
		got := f.pushed(repo)
		if !strings.HasPrefix(got, "prompt from "+repo+"\n") || !strings.Contains(got, "template from "+repo+"\n") {
			t.Errorf("%s: agent received %q", repo, got)
		}
		f.checkPR(repo)
	}
}

func TestExitCode(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		code int
		want string
	}{
		{"help", nil, 0, "Usage:"},
		{"no changes", []string{"exec", "true", "--repo", "owner/ok"}, 0, "no changes detected"},
		{"missing flag", []string{"exec", "true"}, 1, `"repo" not set`},
		{"clone failure", []string{"exec", "true", "--repo", "owner/missing"}, 1, "owner/missing: "},
		{"command failure", []string{"exec", "exit 3", "--repo", "owner/ok"}, 1, "exit status 3"},
		{"PR failure", []string{"exec", "echo > result", "--repo", "owner/no-pr"}, 1, "pull request refused"},
		{"prompt failure", []string{"prompt", "--prompt-file", "missing.md", "--repo", "owner/ok"}, 1, "missing.md"},
		{"learn failure", []string{"learn", "invalid"}, 1, "Error: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, "owner/ok", "owner/no-pr")
			out, code := f.run(tc.args...)
			if code != tc.code || !strings.Contains(out, tc.want) {
				t.Errorf("exit %d, want %d with %q\n%s", code, tc.code, tc.want, out)
			}
		})
	}
}

// Deleting files is a change even when nothing is added or modified.
func TestExecDeleteOnly(t *testing.T) {
	for _, tc := range []struct{ name, command string }{
		{"staged", "git rm -q name"},
		{"unstaged", "rm name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const repo = "owner/ok"
			f := newFixture(t, repo)
			if out, code := f.run("exec", tc.command, "--repo", repo); code != 0 {
				t.Fatalf("exit %d\n%s", code, out)
			}
			if got, want := f.git("remotes/"+repo, "diff", "--name-status", "main", f.branch(repo)), "D\tname"; got != want {
				t.Errorf("pushed diff = %q, want %q", got, want)
			}
			f.checkPR(repo)
		})
	}
}

func TestPartialFailure(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "owner/ok")
	out, code := f.run("exec", "echo done > result", "--repo", "owner/missing,owner/ok")
	if code != 1 || !strings.Contains(out, "owner/missing: ") || strings.Contains(out, "owner/ok: ") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if got := f.pushed("owner/ok"); got != "done" {
		t.Errorf("result = %q", got)
	}
	f.checkPR("owner/ok")
}

// An empty name resolves to the work path itself, which must not be deleted.
func TestEmptyRepoKeepsWorkPath(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "owner/ok")
	if out, code := f.run("exec", "true", "--workpath", ".", "--repo", "owner/ok,"); code != 1 {
		t.Errorf("exit %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(f.cwd, "keep")); err != nil {
		t.Error(err)
	}
}
