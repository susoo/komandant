package launcher

import (
	"reflect"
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

func TestWindowName(t *testing.T) {
	if WindowName(42) != "issue-42" {
		t.Fatalf("got %q", WindowName(42))
	}
}

func TestBuildCommand(t *testing.T) {
	repo := model.RepoConfig{Path: "/r", Session: "foo"}
	cmd := BuildCommand(repo, model.Issue{Number: 7}, "/tmp/p.txt")
	want := []string{
		"tmux", "new-window", "-d",
		"-t", "foo",
		"-n", "issue-7",
		"-c", "/r",
		`claude -w issue-7 --dangerously-skip-permissions "$(cat '/tmp/p.txt')"`,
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

func TestHasWindowSessionMissingErrors(t *testing.T) {
	stub(t, "", "no server running", errFake{})
	if _, err := HasWindow("ghost", "issue-7"); err == nil {
		t.Fatal("expected error when session missing")
	}
}

func TestLaunchError(t *testing.T) {
	stub(t, "", "cannot find session", errFake{})
	if err := Launch(model.RepoConfig{Session: "foo"}, model.Issue{Number: 7}, "/tmp/p"); err == nil {
		t.Fatal("expected launch error")
	}
}

type errFake struct{}

func (errFake) Error() string { return "exit status 1" }
