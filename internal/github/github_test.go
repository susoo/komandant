package github

import (
	"reflect"
	"testing"
	"time"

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
	got := stub(t, `[{"number":7,"title":"T"}]`, "", nil)
	issues, err := ListIssues("owner/repo", "komandant", "all")
	if err != nil {
		t.Fatal(err)
	}
	want := []model.Issue{{Number: 7, Title: "T"}}
	if !reflect.DeepEqual(issues, want) {
		t.Fatalf("issues = %+v", issues)
	}
	wantArgv := []string{"gh", "issue", "list", "-R", "owner/repo",
		"--label", "komandant", "--state", "all", "--limit", "100", "--json", "number,title"}
	if !reflect.DeepEqual(*got, wantArgv) {
		t.Fatalf("argv = %v", *got)
	}
}

func TestListPRsArgvAndParse(t *testing.T) {
	got := stub(t, `[{"number":12,"state":"OPEN"},{"number":9,"state":"CLOSED"}]`, "", nil)
	prs, err := ListPRs("owner/repo", "fix/thing-7")
	if err != nil {
		t.Fatal(err)
	}
	want := []model.PRRef{{Number: 12, State: "OPEN"}, {Number: 9, State: "CLOSED"}}
	if !reflect.DeepEqual(prs, want) {
		t.Fatalf("prs = %+v", prs)
	}
	wantArgv := []string{"gh", "pr", "list", "-R", "owner/repo",
		"--head", "fix/thing-7", "--state", "all", "--json", "number,state", "--limit", "10"}
	if !reflect.DeepEqual(*got, wantArgv) {
		t.Fatalf("argv = %v", *got)
	}
}

func TestViewPRArgvAndParse(t *testing.T) {
	got := stub(t, `{
		"state": "OPEN",
		"url": "https://github.com/owner/repo/pull/12",
		"mergeable": "CONFLICTING",
		"mergeStateStatus": "DIRTY",
		"reviewDecision": "CHANGES_REQUESTED",
		"statusCheckRollup": [
			{"status": "COMPLETED", "conclusion": "FAILURE"},
			{"status": "IN_PROGRESS", "conclusion": ""},
			{"__typename": "StatusContext", "context": "codecov", "state": "SUCCESS"}
		],
		"comments": [
			{"body": "**komandant babysit** round 1/3: failing checks", "createdAt": "2026-07-03T10:00:00Z"}
		]
	}`, "", nil)
	view, err := ViewPR("owner/repo", 12)
	if err != nil {
		t.Fatal(err)
	}
	want := &model.PRView{
		State:            "OPEN",
		URL:              "https://github.com/owner/repo/pull/12",
		Mergeable:        "CONFLICTING",
		MergeStateStatus: "DIRTY",
		ReviewDecision:   "CHANGES_REQUESTED",
		StatusCheckRollup: []model.RollupNode{
			{Status: "COMPLETED", Conclusion: "FAILURE"},
			{Status: "IN_PROGRESS", Conclusion: ""},
			{State: "SUCCESS"},
		},
		Comments: []model.PRComment{
			{Body: "**komandant babysit** round 1/3: failing checks",
				CreatedAt: time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)},
		},
	}
	if !reflect.DeepEqual(view, want) {
		t.Fatalf("view = %+v, want %+v", view, want)
	}
	wantArgv := []string{"gh", "pr", "view", "12", "-R", "owner/repo",
		"--json", "state,url,mergeable,mergeStateStatus,reviewDecision,statusCheckRollup,comments"}
	if !reflect.DeepEqual(*got, wantArgv) {
		t.Fatalf("argv = %v", *got)
	}
}

func TestCommentPRArgv(t *testing.T) {
	got := stub(t, "", "", nil)
	if err := CommentPR("owner/repo", 12, "**komandant babysit** round 1/3: x"); err != nil {
		t.Fatal(err)
	}
	want := []string{"gh", "pr", "comment", "12", "-R", "owner/repo",
		"--body", "**komandant babysit** round 1/3: x"}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("argv = %v", *got)
	}
}

func TestCommentArgv(t *testing.T) {
	got := stub(t, "", "", nil)
	if err := Comment("", "owner/repo", 7, "needs a human"); err != nil {
		t.Fatal(err)
	}
	want := []string{"gh", "issue", "comment", "7", "-R", "owner/repo",
		"--body", "needs a human"}
	if !reflect.DeepEqual(*got, want) {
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
