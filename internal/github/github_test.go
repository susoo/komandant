package github

import (
	"reflect"
	"testing"

	"github.com/susoo/komandant/internal/model"
)

// stub replaces runCmd; records the last argv and returns canned output.
func stub(t *testing.T, stdout, stderr string, err error) *[]string {
	t.Helper()
	var got []string
	orig := runCmd
	runCmd = func(dir string, args ...string) (string, string, error) {
		got = args
		return stdout, stderr, err
	}
	t.Cleanup(func() { runCmd = orig })
	return &got
}

func TestRepoSlugArgvAndParse(t *testing.T) {
	got := stub(t, "owner/repo\n", "", nil)
	slug, err := RepoSlug("/path/to/repo")
	if err != nil {
		t.Fatal(err)
	}
	if slug != "owner/repo" {
		t.Fatalf("slug = %q", slug)
	}
	want := []string{"gh", "repo", "view", "--json", "nameWithOwner", "-q", ".nameWithOwner"}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("argv = %v, want %v", *got, want)
	}
}

func TestRepoSlugEmptyErrors(t *testing.T) {
	stub(t, "  \n", "", nil)
	if _, err := RepoSlug("/p"); err == nil {
		t.Fatal("expected error on empty slug")
	}
}

func TestListIssuesArgvAndParse(t *testing.T) {
	got := stub(t, `[{"number":7,"title":"T","body":"B","url":"U"}]`, "", nil)
	issues, err := ListIssues(model.RepoConfig{Label: "komandant"}, "owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	want := []model.Issue{{Number: 7, Title: "T", Body: "B", URL: "U"}}
	if !reflect.DeepEqual(issues, want) {
		t.Fatalf("issues = %+v", issues)
	}
	wantArgv := []string{"gh", "issue", "list", "-R", "owner/repo",
		"--label", "komandant", "--state", "open", "--json", "number,title,body,url"}
	if !reflect.DeepEqual(*got, wantArgv) {
		t.Fatalf("argv = %v", *got)
	}
}

func TestSwapLabelArgv(t *testing.T) {
	got := stub(t, "", "", nil)
	if err := SwapLabel("owner/repo", 7, "komandant", "komandant-in-progress"); err != nil {
		t.Fatal(err)
	}
	want := []string{"gh", "issue", "edit", "7", "-R", "owner/repo",
		"--remove-label", "komandant", "--add-label", "komandant-in-progress"}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("argv = %v", *got)
	}
}

func TestExistingLabelsArgvAndParse(t *testing.T) {
	got := stub(t, "bug\nkomandant\n  \nkomandant-finished\n", "", nil)
	set, err := ExistingLabels("owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"bug": true, "komandant": true, "komandant-finished": true}
	if !reflect.DeepEqual(set, want) {
		t.Fatalf("set = %v, want %v", set, want)
	}
	wantArgv := []string{"gh", "label", "list", "-R", "owner/repo",
		"--limit", "999", "--json", "name", "-q", ".[].name"}
	if !reflect.DeepEqual(*got, wantArgv) {
		t.Fatalf("argv = %v", *got)
	}
}

func TestCreateLabelArgv(t *testing.T) {
	got := stub(t, "", "", nil)
	if err := CreateLabel("owner/repo", "komandant"); err != nil {
		t.Fatal(err)
	}
	want := []string{"gh", "label", "create", "komandant", "-R", "owner/repo"}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("argv = %v", *got)
	}
}

func TestNonZeroExitErrors(t *testing.T) {
	stub(t, "", "boom", errFake{})
	if _, err := RepoSlug("/p"); err == nil {
		t.Fatal("expected error on non-zero exit")
	}
}

type errFake struct{}

func (errFake) Error() string { return "exit status 1" }
