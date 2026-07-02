package launcher

import (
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
	cmd := BuildCommand(repo, model.Issue{Number: 7, Title: "fix: thing"}, "fix/thing", "/tmp/p.txt")
	want := []string{
		"tmux", "new-window", "-d",
		"-t", "foo",
		"-n", "fix/thing",
		"-c", "/r",
		`claude --remote-control foo-issue-7 -w fix/thing --dangerously-skip-permissions "$(cat '/tmp/p.txt')"`,
	}
	if !reflect.DeepEqual(cmd, want) {
		t.Fatalf("cmd = %#v", cmd)
	}
}

func TestBuildCommandCreatesSession(t *testing.T) {
	stub(t, "", "", errFake{}) // has-session errors → session absent → new-session
	repo := model.RepoConfig{Path: "/r", Session: "foo"}
	cmd := BuildCommand(repo, model.Issue{Number: 7, Title: "fix: thing"}, "fix/thing", "/tmp/p.txt")
	want := []string{
		"tmux", "new-session", "-d",
		"-s", "foo",
		"-n", "fix/thing",
		"-c", "/r",
		`claude --remote-control foo-issue-7 -w fix/thing --dangerously-skip-permissions "$(cat '/tmp/p.txt')"`,
	}
	if !reflect.DeepEqual(cmd, want) {
		t.Fatalf("cmd = %#v", cmd)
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

func TestLaunchError(t *testing.T) {
	stub(t, "", "cannot find session", errFake{})
	if err := Launch(model.RepoConfig{Session: "foo"}, model.Issue{Number: 7}, "fix/thing", "/tmp/p"); err == nil {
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

// controllerInner output for workdir "/wd" with no appended prompt.
const wantInner = `claude --remote-control komandant --dangerously-skip-permissions --effort max --agent komandant-controller --settings '{"claudeMdExcludes":["/wd/CLAUDE.md"]}'`

func TestControllerSpawnCmdSessionMissing(t *testing.T) {
	stub(t, "", "", errFake{}) // has-session errors → session absent
	got, err := ControllerSpawnCmd("/wd", "")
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
	got, err := ControllerSpawnCmd("/wd", "")
	want := []string{
		"tmux", "new-window", "-d",
		"-t", "komandant", "-n", "komandant",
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
	got, err := ControllerSpawnCmd("/wd", "")
	want := []string{
		"tmux", "respawn-window", "-k",
		"-t", "komandant:komandant", "-c", "/wd",
		wantInner,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v err %v", got, err)
	}
}

func TestControllerSpawnCmdAppendsPrompt(t *testing.T) {
	stub(t, "", "", errFake{}) // session absent → new-session
	got, err := ControllerSpawnCmd("/wd", "Managed repos:\n- session \"coach\" → /r")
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
	if err := SpawnController("/wd", ""); err == nil {
		t.Fatal("expected spawn error")
	}
}

func TestEnsureControllerAliveSkipsSpawn(t *testing.T) {
	stub(t, "node\n", "", nil)
	spawned, err := EnsureController("/wd", "")
	if err != nil || spawned {
		t.Fatalf("alive controller: want false,nil got %v,%v", spawned, err)
	}
}

func TestEnsureControllerDeadSpawns(t *testing.T) {
	// list-panes returns a shell (dead), kill+new-session succeed.
	stub(t, "zsh\n", "", nil)
	spawned, err := EnsureController("/wd", "")
	if err != nil || !spawned {
		t.Fatalf("dead controller: want true,nil got %v,%v", spawned, err)
	}
}

type errFake struct{}

func (errFake) Error() string { return "exit status 1" }
