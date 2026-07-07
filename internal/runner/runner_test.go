package runner

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/susoo/komandant/internal/config"
	"github.com/susoo/komandant/internal/model"
	"github.com/susoo/komandant/internal/prompt"
)

func quietLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func baseCfg(repo model.RepoConfig) *config.Config {
	return &config.Config{
		PollInterval:           60,
		TriggerLabel:           "komandant",
		InProgressLabel:        "ip",
		InReviewLabel:          "ir",
		FinishedLabel:          "fin",
		FeedbackLabel:          "fb",
		LogFile:                "x",
		BabysitMaxRounds:       3,
		BabysitCooldownMinutes: 45,
		Repos:                  []model.RepoConfig{repo},
	}
}

// triggerIssues stubs listIssues to return the given issues for the trigger
// label only, so they never leak into the in-review scan. It also pins the
// trigger scan to state "open" — closed issues must never be picked up.
func triggerIssues(issues ...model.Issue) func(string, string, string) ([]model.Issue, error) {
	return func(_, label, state string) ([]model.Issue, error) {
		if label != "komandant" {
			return nil, nil
		}
		if state != "open" {
			return nil, fmt.Errorf("trigger scan must list open issues, got state %q", state)
		}
		return issues, nil
	}
}

// installSeams swaps every seam and restores them after the test.
func installSeams(t *testing.T) {
	t.Helper()
	orig := []any{repoSlug, listIssues, swapLabel, hasWindow, launch, writePrompt, buildCmd,
		controllerAlive, ensureController, controllerCmd, existingLabels, createLabel,
		comment, checkWorkflow, listPRs, viewPR, commentPR, babysitCmd, launchBabysit,
		reap, writeBabysit, now}
	t.Cleanup(func() {
		repoSlug = orig[0].(func(string) (string, error))
		listIssues = orig[1].(func(string, string, string) ([]model.Issue, error))
		swapLabel = orig[2].(func(string, int, string, string) error)
		hasWindow = orig[3].(func(string, string) (bool, error))
		launch = orig[4].(func(model.RepoConfig, model.Issue, string, string, string, string) error)
		writePrompt = orig[5].(func(model.Issue, string, map[string]string, bool) (string, error))
		buildCmd = orig[6].(func(model.RepoConfig, model.Issue, string, string, string, string) []string)
		controllerAlive = orig[7].(func() bool)
		ensureController = orig[8].(func(string, string, string, string) (bool, error))
		controllerCmd = orig[9].(func(string, string, string, string) ([]string, error))
		existingLabels = orig[10].(func(string) (map[string]bool, error))
		createLabel = orig[11].(func(string, string) error)
		comment = orig[12].(func(string, string, int, string) error)
		checkWorkflow = orig[13].(func() error)
		listPRs = orig[14].(func(string, string) ([]model.PRRef, error))
		viewPR = orig[15].(func(string, int) (*model.PRView, error))
		commentPR = orig[16].(func(string, int, string) error)
		babysitCmd = orig[17].(func(model.RepoConfig, int, string, string, string, string) ([]string, error))
		launchBabysit = orig[18].(func(model.RepoConfig, int, string, string, string, string) error)
		reap = orig[19].(func(model.RepoConfig, string, *slog.Logger))
		writeBabysit = orig[20].(func(prompt.BabysitParams) (string, error))
		now = orig[21].(func() time.Time)
	})
	writePrompt = func(model.Issue, string, map[string]string, bool) (string, error) {
		return filepath.Join(t.TempDir(), "p"), nil
	}
	buildCmd = func(model.RepoConfig, model.Issue, string, string, string, string) []string {
		return []string{"tmux", "..."}
	}
	// Controller defaults: alive and a no-op ensure, so tests don't hit real tmux.
	controllerAlive = func() bool { return true }
	ensureController = func(string, string, string, string) (bool, error) { return false, nil }
	controllerCmd = func(string, string, string, string) ([]string, error) { return []string{"tmux", "..."}, nil }
	// Label defaults: all present, so ensureLabels is a no-op and never creates.
	existingLabels = func(string) (map[string]bool, error) {
		return map[string]bool{"komandant": true, "ip": true, "ir": true, "fin": true, "fb": true}, nil
	}
	createLabel = func(string, string) error { return nil }
	comment = func(string, string, int, string) error { return nil }
	// Preflight default: workflow installed.
	checkWorkflow = func() error { return nil }
	// Babysit defaults: no PRs, a benign OPEN view, no-op mutations.
	listPRs = func(string, string) ([]model.PRRef, error) { return nil, nil }
	viewPR = func(string, int) (*model.PRView, error) { return &model.PRView{State: "OPEN"}, nil }
	commentPR = func(string, int, string) error { return nil }
	babysitCmd = func(model.RepoConfig, int, string, string, string, string) ([]string, error) {
		return []string{"tmux", "..."}, nil
	}
	launchBabysit = func(model.RepoConfig, int, string, string, string, string) error { return nil }
	reap = func(model.RepoConfig, string, *slog.Logger) {}
	writeBabysit = func(prompt.BabysitParams) (string, error) {
		return filepath.Join(t.TempDir(), "bp"), nil
	}
	now = time.Now
}

func TestHappyPathSwapsThenLaunches(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	var calls []string
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 7, Title: "fix: thing"})
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(_ string, n int, rm, add string) error {
		calls = append(calls, "swap:"+rm+">"+add)
		return nil
	}
	launch = func(model.RepoConfig, model.Issue, string, string, string, string) error {
		calls = append(calls, "launch")
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	want := []string{"swap:komandant>ip", "launch"}
	if len(calls) != 2 || calls[0] != want[0] || calls[1] != want[1] {
		t.Fatalf("call order = %v, want %v", calls, want)
	}
}

func TestDryRunDoesNotSwap(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	swapped := false
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 7, Title: "fix: thing"})
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(string, int, string, string) error { swapped = true; return nil }
	launch = func(model.RepoConfig, model.Issue, string, string, string, string) error { swapped = true; return nil }
	if err := Run(baseCfg(repo), "/wd", true, true, quietLog()); err != nil {
		t.Fatal(err)
	}
	if swapped {
		t.Fatal("dry-run must not swap or launch")
	}
}

func TestDryRunWritesNoPromptFile(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	writePrompt = func(model.Issue, string, map[string]string, bool) (string, error) {
		t.Fatal("dry-run must not write a prompt file")
		return "", nil
	}
	gotFile := ""
	buildCmd = func(_ model.RepoConfig, _ model.Issue, _ string, promptFile string, _, _ string) []string {
		gotFile = promptFile
		return []string{"tmux", "..."}
	}
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 7, Title: "fix: thing"})
	hasWindow = func(string, string) (bool, error) { return false, nil }
	if err := Run(baseCfg(repo), "/wd", true, true, quietLog()); err != nil {
		t.Fatal(err)
	}
	if gotFile != "<prompt-file>" {
		t.Fatalf("dry-run cmd prompt file = %q, want <prompt-file>", gotFile)
	}
}

func TestLaunchFailureReverts(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	var calls []string
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 7, Title: "fix: thing"})
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(_ string, n int, rm, add string) error {
		calls = append(calls, "swap:"+rm+">"+add)
		return nil
	}
	launch = func(model.RepoConfig, model.Issue, string, string, string, string) error {
		calls = append(calls, "launch-fail")
		return errFake{}
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	want := []string{"swap:komandant>ip", "launch-fail", "swap:ip>komandant"}
	if len(calls) != 3 || calls[0] != want[0] || calls[1] != want[1] || calls[2] != want[2] {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestLaunchFailureRemovesPromptFile(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	promptFile := filepath.Join(t.TempDir(), "prompt.txt")
	writePrompt = func(model.Issue, string, map[string]string, bool) (string, error) {
		if err := os.WriteFile(promptFile, []byte("seed"), 0o600); err != nil {
			t.Fatal(err)
		}
		return promptFile, nil
	}
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 7, Title: "fix: thing"})
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(string, int, string, string) error { return nil }
	launch = func(model.RepoConfig, model.Issue, string, string, string, string) error { return errFake{} }
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(promptFile); !os.IsNotExist(err) {
		t.Fatalf("prompt file must be removed on launch failure, stat err = %v", err)
	}
}

func TestPromptArgsPlumbed(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	cfg := baseCfg(repo)
	cfg.AuditDocs = true
	var gotLabels map[string]string
	gotAudit := false
	writePrompt = func(_ model.Issue, _ string, labels map[string]string, audit bool) (string, error) {
		gotLabels, gotAudit = labels, audit
		return filepath.Join(t.TempDir(), "p"), nil
	}
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 7, Title: "fix: thing"})
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(string, int, string, string) error { return nil }
	launch = func(model.RepoConfig, model.Issue, string, string, string, string) error { return nil }
	if err := Run(cfg, "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	wantLabels := map[string]string{"in_progress": "ip", "in_review": "ir", "feedback": "fb"}
	if !reflect.DeepEqual(gotLabels, wantLabels) || !gotAudit {
		t.Fatalf("labels = %v audit = %v, want %v true", gotLabels, gotAudit, wantLabels)
	}
}

func TestWorkerEffortModelPlumbed(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	cfg := baseCfg(repo)
	cfg.WorkerEffort = "low"
	cfg.WorkerModel = "haiku"
	got := ""
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 7, Title: "fix: thing"})
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(string, int, string, string) error { return nil }
	launch = func(_ model.RepoConfig, _ model.Issue, _, _, effort, modelName string) error {
		got = effort + "/" + modelName
		return nil
	}
	if err := Run(cfg, "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	if got != "low/haiku" {
		t.Fatalf("worker effort/model = %q, want low/haiku", got)
	}
}

func TestBadTitleCommentsThenSwaps(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	var calls []string
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 7, Title: "no conventional prefix"})
	comment = func(_ string, _ string, n int, body string) error {
		calls = append(calls, "comment")
		if n != 7 || !strings.Contains(body, "/komandant:issue") || !strings.Contains(body, "<type>: <description>") {
			t.Errorf("comment body/number wrong: n=%d body=%q", n, body)
		}
		return nil
	}
	swapLabel = func(_ string, n int, rm, add string) error {
		calls = append(calls, "swap:"+rm+">"+add)
		return nil
	}
	launch = func(model.RepoConfig, model.Issue, string, string, string, string) error {
		t.Fatal("must not launch on bad title")
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	want := []string{"comment", "swap:komandant>fb"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestBadTitleCommentFailureSkipsSwap(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 7, Title: "no conventional prefix"})
	comment = func(string, string, int, string) error { return errFake{} }
	swapLabel = func(string, int, string, string) error {
		t.Fatal("must not swap when the comment failed")
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
}

func TestBadTitleDryRunDoesNothing(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 7, Title: "no conventional prefix"})
	comment = func(string, string, int, string) error {
		t.Fatal("dry-run must not comment")
		return nil
	}
	swapLabel = func(string, int, string, string) error {
		t.Fatal("dry-run must not swap")
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, true, quietLog()); err != nil {
		t.Fatal(err)
	}
}

func TestExistingWindowSkips(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	swapped := false
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 7, Title: "fix: thing"})
	hasWindow = func(string, string) (bool, error) { return true, nil }
	swapLabel = func(string, int, string, string) error { swapped = true; return nil }
	launch = func(model.RepoConfig, model.Issue, string, string, string, string) error { swapped = true; return nil }
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	if swapped {
		t.Fatal("must skip when window already exists")
	}
}

func TestClaimErrorSkipsIssueContinuesNext(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	launched := []int{}
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 1, Title: "fix: one"}, model.Issue{Number: 2, Title: "fix: two"})
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(_ string, n int, rm, add string) error {
		if n == 1 && add == "ip" {
			return errFake{} // claim of issue 1 fails
		}
		return nil
	}
	launch = func(_ model.RepoConfig, iss model.Issue, _ string, _ string, _, _ string) error {
		launched = append(launched, iss.Number)
		return nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	if len(launched) != 1 || launched[0] != 2 {
		t.Fatalf("issue 1 claim failed; issue 2 should still launch. launched=%v", launched)
	}
}

func TestRepoSlugFailureAborts(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	repoSlug = func(string) (string, error) { return "", errFake{} }
	listIssues = func(string, string, string) ([]model.Issue, error) {
		t.Fatal("must not list issues if slug resolution failed")
		return nil, nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err == nil {
		t.Fatal("expected startup error when slug unresolvable")
	}
}

func TestPreflightMissingWorkflowAborts(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	checkWorkflow = func() error { return errFake{} }
	repoSlug = func(string) (string, error) {
		t.Fatal("must not resolve slugs when preflight fails")
		return "", nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err == nil {
		t.Fatal("expected startup error when workflow missing")
	}
}

func TestControllerEnsuredEachCycle(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	cfg := baseCfg(repo)
	cfg.ControllerEffort = "medium"
	cfg.ControllerModel = "opus"
	gotDir, gotEffort, gotModel := "", "", ""
	calls := 0
	ensureController = func(dir, _ string, effort, modelName string) (bool, error) {
		calls++
		gotDir, gotEffort, gotModel = dir, effort, modelName
		return true, nil
	}
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = func(string, string, string) ([]model.Issue, error) { return nil, nil }
	if err := Run(cfg, "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || gotDir != "/wd" || gotEffort != "medium" || gotModel != "opus" {
		t.Fatalf("ensureController calls=%d dir=%q effort=%q model=%q, want 1 /wd medium opus",
			calls, gotDir, gotEffort, gotModel)
	}
}

func TestControllerErrorDoesNotBlockPolling(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	launched := false
	ensureController = func(string, string, string, string) (bool, error) { return false, errFake{} }
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = triggerIssues(model.Issue{Number: 7, Title: "fix: thing"})
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(string, int, string, string) error { return nil }
	launch = func(model.RepoConfig, model.Issue, string, string, string, string) error { launched = true; return nil }
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	if !launched {
		t.Fatal("controller failure must not block issue launch")
	}
}

func TestControllerDryRunDoesNotSpawn(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	ensureController = func(string, string, string, string) (bool, error) {
		t.Fatal("dry-run must not ensure/spawn")
		return false, nil
	}
	controllerAlive = func() bool { return false }
	builtFor := ""
	controllerCmd = func(dir, _, _, _ string) ([]string, error) {
		builtFor = dir
		return []string{"tmux", "new-session"}, nil
	}
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = func(string, string, string) ([]model.Issue, error) { return nil, nil }
	if err := Run(baseCfg(repo), "/wd", true, true, quietLog()); err != nil {
		t.Fatal(err)
	}
	if builtFor != "/wd" {
		t.Fatalf("dry-run should log spawn cmd for /wd, got %q", builtFor)
	}
}

func TestEnsureLabelsCreatesMissing(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	existingLabels = func(string) (map[string]bool, error) {
		return map[string]bool{"komandant": true, "ip": true}, nil // ir, fin, fb missing
	}
	var created []string
	createLabel = func(_ string, name string) error { created = append(created, name); return nil }
	listIssues = func(string, string, string) ([]model.Issue, error) { return nil, nil }
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	want := []string{"ir", "fin", "fb"}
	if !reflect.DeepEqual(created, want) {
		t.Fatalf("created = %v, want %v", created, want)
	}
}

func TestEnsureLabelsDryRunCreatesNothing(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	existingLabels = func(string) (map[string]bool, error) { return map[string]bool{}, nil }
	createLabel = func(string, string) error { t.Fatal("dry-run must not create labels"); return nil }
	listIssues = func(string, string, string) ([]model.Issue, error) { return nil, nil }
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	if err := Run(baseCfg(repo), "/wd", true, true, quietLog()); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureLabelsListFailureAborts(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	existingLabels = func(string) (map[string]bool, error) { return nil, errFake{} }
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err == nil {
		t.Fatal("expected abort when label listing fails")
	}
}

type errFake struct{}

func (errFake) Error() string { return "boom" }
