package runner

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/susoo/komandant/internal/model"
	"github.com/susoo/komandant/internal/prompt"
)

// reviewIssues stubs listIssues to return the given issues for the in_review
// label only, so they never leak into the trigger scan. It also pins the
// in_review scan to state "all" — merged PRs auto-close their issues, which
// must stay visible for the finished transition.
func reviewIssues(issues ...model.Issue) func(string, string, string) ([]model.Issue, error) {
	return func(_, label, state string) ([]model.Issue, error) {
		if label != "ir" {
			return nil, nil
		}
		if state != "all" {
			return nil, fmt.Errorf("in_review scan must list all issue states, got %q", state)
		}
		return issues, nil
	}
}

// reviewSeams sets up one in_review issue #7 ("fix: thing" → branch
// fix/thing-7) whose branch has a single PR #12 in the view's state.
func reviewSeams(view model.PRView) {
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = reviewIssues(model.Issue{Number: 7, Title: "fix: thing"})
	listPRs = func(string, string) ([]model.PRRef, error) {
		return []model.PRRef{{Number: 12, State: view.State}}, nil
	}
	viewPR = func(string, int) (*model.PRView, error) { v := view; return &v, nil }
}

func failingView() model.PRView {
	return model.PRView{State: "OPEN", URL: "https://pr/12",
		StatusCheckRollup: []model.RollupNode{{Status: "COMPLETED", Conclusion: "FAILURE"}}}
}

func TestReviewMergedFinishesAndReaps(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	var calls []string
	reviewSeams(model.PRView{State: "MERGED"})
	swapLabel = func(_ string, n int, rm, add string) error {
		calls = append(calls, "swap:"+rm+">"+add)
		return nil
	}
	reap = func(_ model.RepoConfig, branch string, _ *slog.Logger) {
		calls = append(calls, "reap:"+branch)
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	want := []string{"swap:ir>fin", "reap:fix/thing-7"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestReviewMergedSwapFailureSkipsReap(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	reviewSeams(model.PRView{State: "MERGED"})
	swapLabel = func(string, int, string, string) error { return errFake{} }
	reap = func(model.RepoConfig, string, *slog.Logger) {
		t.Fatal("must not reap when the finish swap failed")
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
}

func TestReviewClosedCommentsThenSwaps(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	var calls []string
	reviewSeams(model.PRView{State: "CLOSED", URL: "https://pr/12"})
	comment = func(_ string, _ string, n int, body string) error {
		calls = append(calls, "comment")
		if n != 7 || !strings.Contains(body, "closed without merging") || !strings.Contains(body, "https://pr/12") {
			t.Errorf("comment body/number wrong: n=%d body=%q", n, body)
		}
		return nil
	}
	swapLabel = func(_ string, n int, rm, add string) error {
		calls = append(calls, "swap:"+rm+">"+add)
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	want := []string{"comment", "swap:ir>fb"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestReviewNoPRParksForFeedback(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	var calls []string
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = reviewIssues(model.Issue{Number: 7, Title: "fix: thing"})
	listPRs = func(string, string) ([]model.PRRef, error) { return nil, nil }
	comment = func(_ string, _ string, n int, body string) error {
		calls = append(calls, "comment")
		if !strings.Contains(body, "fix/thing-7") {
			t.Errorf("comment must name the branch: %q", body)
		}
		return nil
	}
	swapLabel = func(_ string, n int, rm, add string) error {
		calls = append(calls, "swap:"+rm+">"+add)
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	want := []string{"comment", "swap:ir>fb"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestReviewBadTitleParksForFeedback(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	var calls []string
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = reviewIssues(model.Issue{Number: 7, Title: "no conventional prefix"})
	listPRs = func(string, string) ([]model.PRRef, error) {
		t.Fatal("must not look up PRs without a branch")
		return nil, nil
	}
	comment = func(string, string, int, string) error { calls = append(calls, "comment"); return nil }
	swapLabel = func(_ string, n int, rm, add string) error {
		calls = append(calls, "swap:"+rm+">"+add)
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	want := []string{"comment", "swap:ir>fb"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestReviewPickPR(t *testing.T) {
	cases := []struct {
		name string
		prs  []model.PRRef
		want int // 0 = none
	}{
		{"prefers OPEN over newer MERGED", []model.PRRef{{Number: 9, State: "MERGED"}, {Number: 5, State: "OPEN"}}, 5},
		{"newest MERGED over CLOSED", []model.PRRef{{Number: 9, State: "CLOSED"}, {Number: 5, State: "MERGED"}, {Number: 3, State: "MERGED"}}, 5},
		{"newest CLOSED as last resort", []model.PRRef{{Number: 9, State: "CLOSED"}, {Number: 3, State: "CLOSED"}}, 9},
		{"none", nil, 0},
	}
	for _, c := range cases {
		got := pickPR(c.prs)
		switch {
		case c.want == 0 && got != nil:
			t.Errorf("%s: want nil, got %+v", c.name, got)
		case c.want != 0 && (got == nil || got.Number != c.want):
			t.Errorf("%s: want #%d, got %+v", c.name, c.want, got)
		}
	}
}

func TestReviewDecisionMatrix(t *testing.T) {
	green := model.PRView{State: "OPEN", Mergeable: "MERGEABLE",
		StatusCheckRollup: []model.RollupNode{{Status: "COMPLETED", Conclusion: "SUCCESS"}}}
	pending := model.PRView{State: "OPEN",
		StatusCheckRollup: []model.RollupNode{{Status: "IN_PROGRESS", Conclusion: ""}}}
	failingPending := model.PRView{State: "OPEN",
		StatusCheckRollup: []model.RollupNode{
			{Status: "COMPLETED", Conclusion: "FAILURE"},
			{Status: "IN_PROGRESS", Conclusion: ""},
		}}
	changes := model.PRView{State: "OPEN", ReviewDecision: "CHANGES_REQUESTED"}
	conflicting := model.PRView{State: "OPEN", Mergeable: "CONFLICTING"}
	dirty := model.PRView{State: "OPEN", MergeStateStatus: "DIRTY"}
	noChecks := model.PRView{State: "OPEN"}
	statusFailing := model.PRView{State: "OPEN",
		StatusCheckRollup: []model.RollupNode{{State: "FAILURE"}}}
	statusPending := model.PRView{State: "OPEN",
		StatusCheckRollup: []model.RollupNode{{State: "PENDING"}}}
	statusGreenCheckFailing := model.PRView{State: "OPEN",
		StatusCheckRollup: []model.RollupNode{
			{State: "SUCCESS"},
			{Status: "COMPLETED", Conclusion: "FAILURE"},
		}}
	statusPendingCheckFailing := model.PRView{State: "OPEN",
		StatusCheckRollup: []model.RollupNode{
			{State: "PENDING"},
			{Status: "COMPLETED", Conclusion: "FAILURE"},
		}}

	cases := []struct {
		name      string
		view      model.PRView
		wantClaim bool
	}{
		{"green waiting for review", green, false},
		{"checks still pending", pending, false},
		{"failing but rollup not settled", failingPending, false},
		{"no checks at all", noChecks, false},
		{"checks failing", failingView(), true},
		{"legacy status failing", statusFailing, true},
		{"legacy status pending", statusPending, false},
		{"green legacy status must not read as pending", statusGreenCheckFailing, true},
		{"pending legacy status holds back failing check", statusPendingCheckFailing, false},
		{"changes requested", changes, true},
		{"mergeable CONFLICTING", conflicting, true},
		{"mergeStateStatus DIRTY", dirty, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			installSeams(t)
			repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
			reviewSeams(c.view)
			claimed := false
			commentPR = func(string, int, string) error { claimed = true; return nil }
			swapLabel = func(string, int, string, string) error {
				t.Fatal("open PR must never swap labels")
				return nil
			}
			if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
				t.Fatal(err)
			}
			if claimed != c.wantClaim {
				t.Fatalf("claimed = %v, want %v", claimed, c.wantClaim)
			}
		})
	}
}

func TestBabysitClaimBeforeSpawn(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	var calls []string
	reviewSeams(failingView())
	commentPR = func(_ string, n int, body string) error {
		calls = append(calls, "claim")
		if n != 12 || body != "**komandant babysit** round 1/3: failing checks" {
			t.Errorf("claim wrong: n=%d body=%q", n, body)
		}
		return nil
	}
	launchBabysit = func(_ model.RepoConfig, n int, branch, _, _, _ string) error {
		calls = append(calls, "spawn")
		if n != 7 || branch != "fix/thing-7" {
			t.Errorf("spawn wrong: n=%d branch=%q", n, branch)
		}
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	want := []string{"claim", "spawn"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestBabysitClaimFailureSkipsSpawn(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	reviewSeams(failingView())
	commentPR = func(string, int, string) error { return errFake{} }
	launchBabysit = func(model.RepoConfig, int, string, string, string, string) error {
		t.Fatal("must not spawn when the claim comment failed")
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
}

func TestBabysitMaxRoundsParksForFeedback(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	var calls []string
	view := failingView()
	view.Comments = []model.PRComment{
		{Body: "**komandant babysit** round 1/3: failing checks"},
		{Body: "just a human comment"},
		{Body: "**komandant babysit** round 2/3: failing checks"},
		{Body: "**komandant babysit** round 3/3: failing checks"},
	}
	reviewSeams(view)
	commentPR = func(string, int, string) error {
		t.Fatal("must not claim another round past the budget")
		return nil
	}
	launchBabysit = func(model.RepoConfig, int, string, string, string, string) error {
		t.Fatal("must not spawn past the budget")
		return nil
	}
	comment = func(_ string, _ string, n int, body string) error {
		calls = append(calls, "comment")
		if !strings.Contains(body, "needs a human") || !strings.Contains(body, "failing checks") {
			t.Errorf("comment body wrong: %q", body)
		}
		return nil
	}
	swapLabel = func(_ string, n int, rm, add string) error {
		calls = append(calls, "swap:"+rm+">"+add)
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	want := []string{"comment", "swap:ir>fb"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestBabysitMaxRoundsWaitsForFinalCooldown(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	t0 := time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return t0 }
	view := failingView()
	view.Comments = []model.PRComment{
		{Body: "**komandant babysit** round 1/3: failing checks", CreatedAt: t0.Add(-3 * time.Hour)},
		{Body: "**komandant babysit** round 2/3: failing checks", CreatedAt: t0.Add(-2 * time.Hour)},
		{Body: "**komandant babysit** round 3/3: failing checks", CreatedAt: t0.Add(-10 * time.Minute)},
	}
	reviewSeams(view)
	commentPR = func(string, int, string) error {
		t.Fatal("must not claim past the budget")
		return nil
	}
	comment = func(string, string, int, string) error {
		t.Fatal("must not park while the final round is inside its cooldown")
		return nil
	}
	swapLabel = func(string, int, string, string) error {
		t.Fatal("must not swap while the final round is inside its cooldown")
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
}

func TestBabysitCooldownWaits(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	t0 := time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return t0 }
	view := failingView()
	view.Comments = []model.PRComment{
		{Body: "**komandant babysit** round 1/3: failing checks", CreatedAt: t0.Add(-10 * time.Minute)},
	}
	reviewSeams(view)
	commentPR = func(string, int, string) error {
		t.Fatal("must not claim during cooldown")
		return nil
	}
	launchBabysit = func(model.RepoConfig, int, string, string, string, string) error {
		t.Fatal("must not spawn during cooldown")
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
}

func TestBabysitCooldownLapsedClaimsNextRound(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	t0 := time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return t0 }
	view := failingView()
	view.Comments = []model.PRComment{
		{Body: "**komandant babysit** round 1/3: failing checks", CreatedAt: t0.Add(-3 * time.Hour)},
		{Body: "not a marker, ignored", CreatedAt: t0.Add(-time.Minute)},
		{Body: "**komandant babysit** round 2/3: failing checks", CreatedAt: t0.Add(-2 * time.Hour)},
	}
	reviewSeams(view)
	gotBody := ""
	commentPR = func(_ string, _ int, body string) error { gotBody = body; return nil }
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	if gotBody != "**komandant babysit** round 3/3: failing checks" {
		t.Fatalf("claim body = %q", gotBody)
	}
}

func TestBabysitDryRunNoMutations(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	reviewSeams(failingView())
	commentPR = func(string, int, string) error { t.Fatal("dry-run must not claim"); return nil }
	swapLabel = func(string, int, string, string) error { t.Fatal("dry-run must not swap"); return nil }
	launchBabysit = func(model.RepoConfig, int, string, string, string, string) error {
		t.Fatal("dry-run must not spawn")
		return nil
	}
	writeBabysit = func(prompt.BabysitParams) (string, error) {
		t.Fatal("dry-run must not write a prompt file")
		return "", nil
	}
	gotFile := ""
	babysitCmd = func(_ model.RepoConfig, _ int, _ string, promptFile string, _, _ string) ([]string, error) {
		gotFile = promptFile
		return []string{"tmux", "..."}, nil
	}
	if err := Run(baseCfg(repo), "/wd", true, true, quietLog()); err != nil {
		t.Fatal(err)
	}
	if gotFile != "<prompt-file>" {
		t.Fatalf("dry-run cmd prompt file = %q, want <prompt-file>", gotFile)
	}
}

func TestReviewMergedDryRunNoMutations(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	reviewSeams(model.PRView{State: "MERGED"})
	swapLabel = func(string, int, string, string) error { t.Fatal("dry-run must not swap"); return nil }
	reap = func(model.RepoConfig, string, *slog.Logger) { t.Fatal("dry-run must not reap") }
	if err := Run(baseCfg(repo), "/wd", true, true, quietLog()); err != nil {
		t.Fatal(err)
	}
}

func TestReviewClosedDryRunNoMutations(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	reviewSeams(model.PRView{State: "CLOSED"})
	comment = func(string, string, int, string) error { t.Fatal("dry-run must not comment"); return nil }
	swapLabel = func(string, int, string, string) error { t.Fatal("dry-run must not swap"); return nil }
	if err := Run(baseCfg(repo), "/wd", true, true, quietLog()); err != nil {
		t.Fatal(err)
	}
}

func TestBabysitPromptAndEffortModelPlumbed(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	cfg := baseCfg(repo)
	cfg.BabysitEffort = "low"
	cfg.BabysitModel = "haiku"
	reviewSeams(failingView())
	var gotParams prompt.BabysitParams
	writeBabysit = func(p prompt.BabysitParams) (string, error) {
		gotParams = p
		return filepath.Join(t.TempDir(), "bp"), nil
	}
	got := ""
	launchBabysit = func(_ model.RepoConfig, _ int, _, _, effort, modelName string) error {
		got = effort + "/" + modelName
		return nil
	}
	if err := Run(cfg, "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	if got != "low/haiku" {
		t.Fatalf("babysit effort/model = %q, want low/haiku", got)
	}
	wantParams := prompt.BabysitParams{
		Issue: 7, Slug: "owner/repo", Branch: "fix/thing-7",
		PR: 12, PRURL: "https://pr/12",
		Round: 1, MaxRounds: 3, Reasons: "failing checks",
	}
	if gotParams != wantParams {
		t.Fatalf("params = %+v, want %+v", gotParams, wantParams)
	}
}

func TestBabysitSpawnFailureNoRevertRemovesPromptFile(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	reviewSeams(failingView())
	promptFile := filepath.Join(t.TempDir(), "bp.txt")
	writeBabysit = func(prompt.BabysitParams) (string, error) {
		if err := os.WriteFile(promptFile, []byte("seed"), 0o600); err != nil {
			t.Fatal(err)
		}
		return promptFile, nil
	}
	launchBabysit = func(model.RepoConfig, int, string, string, string, string) error { return errFake{} }
	swapLabel = func(string, int, string, string) error {
		t.Fatal("spawn failure must not swap labels — the marker is the burned round")
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(promptFile); !os.IsNotExist(err) {
		t.Fatalf("prompt file must be removed on spawn failure, stat err = %v", err)
	}
}

func TestReviewErrorSkipsIssueContinuesNext(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = reviewIssues(
		model.Issue{Number: 1, Title: "fix: one"},
		model.Issue{Number: 2, Title: "fix: two"},
	)
	listPRs = func(_, branch string) ([]model.PRRef, error) {
		if branch == "fix/one-1" {
			return []model.PRRef{{Number: 11, State: "OPEN"}}, nil
		}
		return []model.PRRef{{Number: 22, State: "OPEN"}}, nil
	}
	viewPR = func(_ string, n int) (*model.PRView, error) {
		if n == 11 {
			return nil, errFake{}
		}
		v := failingView()
		return &v, nil
	}
	claimed := []int{}
	commentPR = func(_ string, n int, _ string) error { claimed = append(claimed, n); return nil }
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 || claimed[0] != 22 {
		t.Fatalf("issue 1 view failed; issue 2 should still be claimed. claimed=%v", claimed)
	}
}
