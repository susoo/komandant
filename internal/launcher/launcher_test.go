package launcher

import (
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/susoo/komandant/internal/model"
)

func stub(t *testing.T, stdout, stderr string, err error) *[]string {
	t.Helper()
	var got []string
	orig := runCmd
	runCmd = func(args ...string) (string, string, error) {
		got = args
		return stdout, stderr, err
	}
	t.Cleanup(func() { runCmd = orig })
	return &got
}

func TestBranchName(t *testing.T) {
	cases := []struct{ title, want string }{
		{"fix: blabla bla", "fix/blabla-bla-43"},
		{"feat: Add OAuth login!", "feat/add-oauth-login-43"},
		{"chore(deps)!: bump  go   modules", "chore/bump-go-modules-43"},
	}
	for _, c := range cases {
		got, err := BranchName(model.Issue{Number: 43, Title: c.title})
		if err != nil || got != c.want {
			t.Fatalf("BranchName(%q) = %q, %v; want %q", c.title, got, err, c.want)
		}
	}
}

func TestBranchNameTruncatesToClaudeLimit(t *testing.T) {
	// claude's `-w` rejects worktree names > 64 chars. BranchName must cap the
	// slug while keeping the "<type>/" prefix and "-<number>" suffix intact and
	// leaving no dangling hyphen. This exact title/number produced the 76-char
	// name that silently killed issue #122's worker.
	long := "fix: persistence safety for scheduling notes merge read back fail loud m0"
	want := "fix/persistence-safety-for-scheduling-notes-merge-read-back-122"
	got, err := BranchName(model.Issue{Number: 122, Title: long})
	if err != nil {
		t.Fatalf("BranchName error: %v", err)
	}
	if len(got) > 64 {
		t.Fatalf("BranchName = %q (len %d); want <= 64", got, len(got))
	}
	if got != want {
		t.Fatalf("BranchName = %q; want %q", got, want)
	}
}

func TestBranchNameRejectsNonConventional(t *testing.T) {
	if _, err := BranchName(model.Issue{Number: 1, Title: "blabla bla"}); err == nil {
		t.Fatal("want error for title without \"type:\" prefix")
	}
	if _, err := BranchName(model.Issue{Number: 2, Title: "fix: !!!"}); err == nil {
		t.Fatal("want error for empty slug")
	}
}

func TestBuildCommand(t *testing.T) {
	stub(t, "", "", nil) // has-session ok → session exists → new-window
	repo := model.RepoConfig{Path: "/r", Session: "foo"}
	cmd := BuildCommand(repo, model.Issue{Number: 7, Title: "fix: thing"}, "fix/thing", "/tmp/p.txt", "", "")
	want := []string{
		"tmux", "new-window", "-d",
		"-t", "=foo",
		"-n", "fix/thing",
		"-c", "/r",
		`claude --remote-control foo-issue-7 -w fix/thing --dangerously-skip-permissions "$(cat '/tmp/p.txt'; rm -f '/tmp/p.txt')"`,
	}
	if !reflect.DeepEqual(cmd, want) {
		t.Fatalf("cmd = %#v", cmd)
	}
}

func TestBuildCommandCreatesSession(t *testing.T) {
	stub(t, "", "", errFake{}) // has-session errors → session absent → new-session
	repo := model.RepoConfig{Path: "/r", Session: "foo"}
	cmd := BuildCommand(repo, model.Issue{Number: 7, Title: "fix: thing"}, "fix/thing", "/tmp/p.txt", "", "")
	want := []string{
		"tmux", "new-session", "-d",
		"-s", "foo",
		"-n", "fix/thing",
		"-c", "/r",
		`claude --remote-control foo-issue-7 -w fix/thing --dangerously-skip-permissions "$(cat '/tmp/p.txt'; rm -f '/tmp/p.txt')"`,
	}
	if !reflect.DeepEqual(cmd, want) {
		t.Fatalf("cmd = %#v", cmd)
	}
}

func TestBuildCommandEffortModelFlags(t *testing.T) {
	stub(t, "", "", nil)
	repo := model.RepoConfig{Path: "/r", Session: "foo"}
	cmd := BuildCommand(repo, model.Issue{Number: 7, Title: "fix: thing"}, "fix/thing", "/tmp/p.txt", "low", "haiku")
	wantInner := `claude --remote-control foo-issue-7 -w fix/thing --dangerously-skip-permissions --effort low --model haiku "$(cat '/tmp/p.txt'; rm -f '/tmp/p.txt')"`
	if got := cmd[len(cmd)-1]; got != wantInner {
		t.Fatalf("inner = %q, want %q", got, wantInner)
	}
}

func TestHasWindowTrueFalse(t *testing.T) {
	stub(t, "main\nissue-7\nother\n", "", nil)
	ok, err := HasWindow("foo", "issue-7")
	if err != nil || !ok {
		t.Fatalf("want true,nil got %v,%v", ok, err)
	}
	stub(t, "main\nother\n", "", nil)
	ok, err = HasWindow("foo", "issue-7")
	if err != nil || ok {
		t.Fatalf("want false,nil got %v,%v", ok, err)
	}
}

func TestHasWindowSessionMissing(t *testing.T) {
	// has-session errors → session absent → no window, no error (launch creates it).
	stub(t, "", "no server running", errFake{})
	ok, err := HasWindow("ghost", "issue-7")
	if err != nil || ok {
		t.Fatalf("want false,nil got %v,%v", ok, err)
	}
}

const babysitInner = `claude --remote-control foo-issue-7 -w fix/thing-7 --dangerously-skip-permissions "$(cat '/tmp/p.txt'; rm -f '/tmp/p.txt')"`

func TestBabysitCommandRespawnsExistingWindow(t *testing.T) {
	// has-session ok; list-windows has an exact "fix/thing-7" → respawn by id.
	stub(t, "@1 main\n@2 fix/thing-7\n@3 fix/thing-71\n", "", nil)
	repo := model.RepoConfig{Path: "/r", Session: "foo"}
	cmd, err := BabysitCommand(repo, 7, "fix/thing-7", "/tmp/p.txt", "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"tmux", "respawn-window", "-k",
		"-t", "=foo:@2",
		"-c", "/r",
		babysitInner,
	}
	if !reflect.DeepEqual(cmd, want) {
		t.Fatalf("cmd = %#v", cmd)
	}
}

func TestBabysitCommandNewWindowWhenAbsent(t *testing.T) {
	// has-session ok; list-windows has no exact match (prefix only) → new-window.
	stub(t, "@1 main\n@2 fix/thing-71\n", "", nil)
	repo := model.RepoConfig{Path: "/r", Session: "foo"}
	cmd, err := BabysitCommand(repo, 7, "fix/thing-7", "/tmp/p.txt", "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"tmux", "new-window", "-d",
		"-t", "=foo",
		"-n", "fix/thing-7",
		"-c", "/r",
		babysitInner,
	}
	if !reflect.DeepEqual(cmd, want) {
		t.Fatalf("cmd = %#v", cmd)
	}
}

func TestBabysitCommandCreatesSession(t *testing.T) {
	stub(t, "", "", errFake{}) // has-session errors → session absent → new-session
	repo := model.RepoConfig{Path: "/r", Session: "foo"}
	cmd, err := BabysitCommand(repo, 7, "fix/thing-7", "/tmp/p.txt", "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"tmux", "new-session", "-d",
		"-s", "foo",
		"-n", "fix/thing-7",
		"-c", "/r",
		babysitInner,
	}
	if !reflect.DeepEqual(cmd, want) {
		t.Fatalf("cmd = %#v", cmd)
	}
}

func TestBabysitCommandEffortModelFlags(t *testing.T) {
	stub(t, "@1 fix/thing-7\n", "", nil)
	repo := model.RepoConfig{Path: "/r", Session: "foo"}
	cmd, err := BabysitCommand(repo, 7, "fix/thing-7", "/tmp/p.txt", "low", "haiku")
	if err != nil {
		t.Fatal(err)
	}
	wantInner := `claude --remote-control foo-issue-7 -w fix/thing-7 --dangerously-skip-permissions --effort low --model haiku "$(cat '/tmp/p.txt'; rm -f '/tmp/p.txt')"`
	if got := cmd[len(cmd)-1]; got != wantInner {
		t.Fatalf("inner = %q, want %q", got, wantInner)
	}
}

// stubSeq replaces runCmd with fn and records every argv.
func stubSeq(t *testing.T, fn func(args []string) (string, string, error)) *[][]string {
	t.Helper()
	var calls [][]string
	orig := runCmd
	runCmd = func(args ...string) (string, string, error) {
		calls = append(calls, args)
		return fn(args)
	}
	t.Cleanup(func() { runCmd = orig })
	return &calls
}

func quietLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

const reapPorcelain = "worktree /r\nHEAD aaa\nbranch refs/heads/master\n\n" +
	"worktree /r-fix-thing-7\nHEAD bbb\nbranch refs/heads/fix/thing-7\n"

func TestReapKillsWindowRemovesWorktreeDeletesBranch(t *testing.T) {
	calls := stubSeq(t, func(args []string) (string, string, error) {
		switch args[1] {
		case "list-windows":
			return "@1 main\n@2 fix/thing-7\n", "", nil
		case "-C":
			if args[3] == "worktree" && args[4] == "list" {
				return reapPorcelain, "", nil
			}
		}
		return "", "", nil
	})
	Reap(model.RepoConfig{Path: "/r", Session: "foo"}, "fix/thing-7", quietLog())
	want := [][]string{
		{"tmux", "has-session", "-t", "=foo"},
		{"tmux", "list-windows", "-t", "=foo", "-F", "#{window_id} #{window_name}"},
		{"tmux", "kill-window", "-t", "=foo:@2"},
		{"git", "-C", "/r", "worktree", "list", "--porcelain"},
		{"git", "-C", "/r", "worktree", "remove", "/r-fix-thing-7"},
		{"git", "-C", "/r", "branch", "-d", "fix/thing-7"},
	}
	if !reflect.DeepEqual(*calls, want) {
		t.Fatalf("calls = %#v, want %#v", *calls, want)
	}
}

func TestReapNoWindowNoWorktreeStillDeletesBranch(t *testing.T) {
	calls := stubSeq(t, func(args []string) (string, string, error) {
		switch args[1] {
		case "has-session":
			return "", "", errFake{} // session gone → no window to kill
		case "-C":
			if args[3] == "worktree" && args[4] == "list" {
				return "worktree /r\nHEAD aaa\nbranch refs/heads/master\n", "", nil
			}
		}
		return "", "", nil
	})
	Reap(model.RepoConfig{Path: "/r", Session: "foo"}, "fix/thing-7", quietLog())
	want := [][]string{
		{"tmux", "has-session", "-t", "=foo"},
		{"git", "-C", "/r", "worktree", "list", "--porcelain"},
		{"git", "-C", "/r", "branch", "-d", "fix/thing-7"},
	}
	if !reflect.DeepEqual(*calls, want) {
		t.Fatalf("calls = %#v, want %#v", *calls, want)
	}
}

func TestReapDirtyWorktreeSkipsBranchDelete(t *testing.T) {
	calls := stubSeq(t, func(args []string) (string, string, error) {
		switch args[1] {
		case "list-windows":
			return "@2 fix/thing-7\n", "", nil
		case "-C":
			switch args[4] {
			case "list":
				return reapPorcelain, "", nil
			case "remove":
				return "", "fatal: working tree is dirty", errFake{}
			}
		}
		return "", "", nil
	})
	Reap(model.RepoConfig{Path: "/r", Session: "foo"}, "fix/thing-7", quietLog())
	last := (*calls)[len(*calls)-1]
	if last[len(last)-1] != "/r-fix-thing-7" {
		t.Fatalf("branch -d must be skipped when worktree remove fails; last call = %v", last)
	}
}

func TestReapKillWindowFailureContinues(t *testing.T) {
	calls := stubSeq(t, func(args []string) (string, string, error) {
		switch args[1] {
		case "list-windows":
			return "@2 fix/thing-7\n", "", nil
		case "kill-window":
			return "", "boom", errFake{}
		case "-C":
			if args[4] == "list" {
				return reapPorcelain, "", nil
			}
		}
		return "", "", nil
	})
	Reap(model.RepoConfig{Path: "/r", Session: "foo"}, "fix/thing-7", quietLog())
	last := (*calls)[len(*calls)-1]
	if last[len(last)-1] != "fix/thing-7" || last[3] != "branch" {
		t.Fatalf("worktree/branch cleanup must continue after kill-window failure; last call = %v", last)
	}
}

func TestWorktreeFor(t *testing.T) {
	if got := worktreeFor(reapPorcelain, "fix/thing-7"); got != "/r-fix-thing-7" {
		t.Fatalf("worktreeFor = %q", got)
	}
	if got := worktreeFor(reapPorcelain, "fix/other"); got != "" {
		t.Fatalf("worktreeFor(missing) = %q, want \"\"", got)
	}
}

func TestLaunchError(t *testing.T) {
	stub(t, "", "cannot find session", errFake{})
	if err := Launch(model.RepoConfig{Session: "foo"}, model.Issue{Number: 7}, "fix/thing", "/tmp/p", "", ""); err == nil {
		t.Fatal("expected launch error")
	}
}

func TestControllerAlive(t *testing.T) {
	cases := []struct {
		stdout string
		err    error
		want   bool
	}{
		{"node\n", nil, true},
		{"claude\n", nil, true},
		{"zsh\n", nil, false},
		{"bash\n", nil, false},
		{"", nil, false},
		{"", errFake{}, false}, // no session/window
	}
	for _, c := range cases {
		stub(t, c.stdout, "", c.err)
		if got := ControllerAlive(); got != c.want {
			t.Fatalf("ControllerAlive(%q,%v) = %v, want %v", c.stdout, c.err, got, c.want)
		}
	}
}

// controllerInner output for workdir "/wd" with no appended prompt or effort/model.
const wantInner = `claude --remote-control komandant --dangerously-skip-permissions --agent komandant:komandant-controller --settings '{"claudeMdExcludes":["/wd/CLAUDE.md"]}'`

func TestControllerSpawnCmdSessionMissing(t *testing.T) {
	stub(t, "", "", errFake{}) // has-session errors → session absent
	got, err := ControllerSpawnCmd("/wd", "", "", "")
	want := []string{
		"tmux", "new-session", "-d",
		"-s", "komandant", "-n", "komandant",
		"-c", "/wd",
		wantInner,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v err %v", got, err)
	}
}

func TestControllerSpawnCmdWindowMissing(t *testing.T) {
	// has-session ok (nil); list-windows lacks "komandant" (only the typo'd one).
	stub(t, "komandat\nother\n", "", nil)
	got, err := ControllerSpawnCmd("/wd", "", "", "")
	want := []string{
		"tmux", "new-window", "-d",
		"-t", "=komandant", "-n", "komandant",
		"-c", "/wd",
		wantInner,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v err %v", got, err)
	}
}

func TestControllerSpawnCmdWindowDead(t *testing.T) {
	// has-session ok; list-windows contains "komandant" → respawn that window.
	stub(t, "komandant\nkomandat\n", "", nil)
	got, err := ControllerSpawnCmd("/wd", "", "", "")
	want := []string{
		"tmux", "respawn-window", "-k",
		"-t", "=komandant:komandant", "-c", "/wd",
		wantInner,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v err %v", got, err)
	}
}

func TestControllerSpawnCmdEffortModelFlags(t *testing.T) {
	stub(t, "", "", errFake{}) // session absent → new-session
	got, err := ControllerSpawnCmd("/wd", "", "max", "opus")
	if err != nil {
		t.Fatal(err)
	}
	wantFlagged := `claude --remote-control komandant --dangerously-skip-permissions --effort max --model opus --agent komandant:komandant-controller --settings '{"claudeMdExcludes":["/wd/CLAUDE.md"]}'`
	if inner := got[len(got)-1]; inner != wantFlagged {
		t.Fatalf("inner = %q, want %q", inner, wantFlagged)
	}
}

func TestControllerSpawnCmdAppendsPrompt(t *testing.T) {
	stub(t, "", "", errFake{}) // session absent → new-session
	got, err := ControllerSpawnCmd("/wd", "Managed repos:\n- session \"coach\" → /r", "", "")
	if err != nil {
		t.Fatal(err)
	}
	inner := got[len(got)-1]
	wantSuffix := ` --append-system-prompt 'Managed repos:` + "\n" + `- session "coach" → /r'`
	if !strings.HasSuffix(inner, wantSuffix) {
		t.Fatalf("inner = %q, want suffix %q", inner, wantSuffix)
	}
}

func TestSpawnControllerError(t *testing.T) {
	// stub captures the final call (new-session) and returns the error for it.
	stub(t, "", "boom", errFake{})
	if err := SpawnController("/wd", "", "", ""); err == nil {
		t.Fatal("expected spawn error")
	}
}

func TestEnsureControllerAliveSkipsSpawn(t *testing.T) {
	stub(t, "node\n", "", nil)
	spawned, err := EnsureController("/wd", "", "", "")
	if err != nil || spawned {
		t.Fatalf("alive controller: want false,nil got %v,%v", spawned, err)
	}
}

func TestEnsureControllerDeadSpawns(t *testing.T) {
	// list-panes returns a shell (dead), kill+new-session succeed.
	stub(t, "zsh\n", "", nil)
	spawned, err := EnsureController("/wd", "", "", "")
	if err != nil || !spawned {
		t.Fatalf("dead controller: want true,nil got %v,%v", spawned, err)
	}
}

type errFake struct{}

func (errFake) Error() string { return "exit status 1" }
