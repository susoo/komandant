package runner

import (
	"io"
	"log/slog"
	"reflect"
	"testing"

	"github.com/susoo/komandant/internal/config"
	"github.com/susoo/komandant/internal/model"
)

func quietLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func baseCfg(repo model.RepoConfig) *config.Config {
	return &config.Config{
		PollInterval:    60,
		TriggerLabel:    "komandant",
		InProgressLabel: "ip",
		FinishedLabel:   "fin",
		FeedbackLabel:   "fb",
		LogFile:         "x",
		Repos:           []model.RepoConfig{repo},
	}
}

// installSeams swaps every seam and restores them after the test.
func installSeams(t *testing.T) {
	t.Helper()
	orig := []any{repoSlug, listIssues, swapLabel, hasWindow, launch, writePrompt, buildCmd,
		controllerAlive, ensureController, controllerCmd, existingLabels, createLabel}
	t.Cleanup(func() {
		repoSlug = orig[0].(func(string) (string, error))
		listIssues = orig[1].(func(model.RepoConfig, string) ([]model.Issue, error))
		swapLabel = orig[2].(func(string, int, string, string) error)
		hasWindow = orig[3].(func(string, string) (bool, error))
		launch = orig[4].(func(model.RepoConfig, model.Issue, string, string) error)
		writePrompt = orig[5].(func(model.Issue, string, map[string]string) (string, error))
		buildCmd = orig[6].(func(model.RepoConfig, model.Issue, string, string) []string)
		controllerAlive = orig[7].(func() bool)
		ensureController = orig[8].(func(string, string) (bool, error))
		controllerCmd = orig[9].(func(string, string) ([]string, error))
		existingLabels = orig[10].(func(string) (map[string]bool, error))
		createLabel = orig[11].(func(string, string) error)
	})
	writePrompt = func(model.Issue, string, map[string]string) (string, error) { return "/tmp/p", nil }
	buildCmd = func(model.RepoConfig, model.Issue, string, string) []string { return []string{"tmux", "..."} }
	// Controller defaults: alive and a no-op ensure, so tests don't hit real tmux.
	controllerAlive = func() bool { return true }
	ensureController = func(string, string) (bool, error) { return false, nil }
	controllerCmd = func(string, string) ([]string, error) { return []string{"tmux", "..."}, nil }
	// Label defaults: all present, so ensureLabels is a no-op and never creates.
	existingLabels = func(string) (map[string]bool, error) {
		return map[string]bool{"komandant": true, "ip": true, "fin": true, "fb": true}, nil
	}
	createLabel = func(string, string) error { return nil }
}

func TestHappyPathSwapsThenLaunches(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	var calls []string
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = func(model.RepoConfig, string) ([]model.Issue, error) {
		return []model.Issue{{Number: 7, Title: "fix: thing"}}, nil
	}
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(_ string, n int, rm, add string) error {
		calls = append(calls, "swap:"+rm+">"+add)
		return nil
	}
	launch = func(model.RepoConfig, model.Issue, string, string) error {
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
	listIssues = func(model.RepoConfig, string) ([]model.Issue, error) {
		return []model.Issue{{Number: 7, Title: "fix: thing"}}, nil
	}
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(string, int, string, string) error { swapped = true; return nil }
	launch = func(model.RepoConfig, model.Issue, string, string) error { swapped = true; return nil }
	if err := Run(baseCfg(repo), "/wd", true, true, quietLog()); err != nil {
		t.Fatal(err)
	}
	if swapped {
		t.Fatal("dry-run must not swap or launch")
	}
}

func TestLaunchFailureReverts(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	var calls []string
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = func(model.RepoConfig, string) ([]model.Issue, error) {
		return []model.Issue{{Number: 7, Title: "fix: thing"}}, nil
	}
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(_ string, n int, rm, add string) error {
		calls = append(calls, "swap:"+rm+">"+add)
		return nil
	}
	launch = func(model.RepoConfig, model.Issue, string, string) error {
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

func TestExistingWindowSkips(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	swapped := false
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = func(model.RepoConfig, string) ([]model.Issue, error) {
		return []model.Issue{{Number: 7, Title: "fix: thing"}}, nil
	}
	hasWindow = func(string, string) (bool, error) { return true, nil }
	swapLabel = func(string, int, string, string) error { swapped = true; return nil }
	launch = func(model.RepoConfig, model.Issue, string, string) error { swapped = true; return nil }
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
	listIssues = func(model.RepoConfig, string) ([]model.Issue, error) {
		return []model.Issue{{Number: 1, Title: "fix: one"}, {Number: 2, Title: "fix: two"}}, nil
	}
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(_ string, n int, rm, add string) error {
		if n == 1 && add == "ip" {
			return errFake{} // claim of issue 1 fails
		}
		return nil
	}
	launch = func(_ model.RepoConfig, iss model.Issue, _ string, _ string) error {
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
	listIssues = func(model.RepoConfig, string) ([]model.Issue, error) {
		t.Fatal("must not list issues if slug resolution failed")
		return nil, nil
	}
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err == nil {
		t.Fatal("expected startup error when slug unresolvable")
	}
}

func TestControllerEnsuredEachCycle(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	gotDir := ""
	calls := 0
	ensureController = func(dir, _ string) (bool, error) { calls++; gotDir = dir; return true, nil }
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = func(model.RepoConfig, string) ([]model.Issue, error) { return nil, nil }
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || gotDir != "/wd" {
		t.Fatalf("ensureController calls=%d dir=%q, want 1 /wd", calls, gotDir)
	}
}

func TestControllerErrorDoesNotBlockPolling(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	launched := false
	ensureController = func(string, string) (bool, error) { return false, errFake{} }
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = func(model.RepoConfig, string) ([]model.Issue, error) {
		return []model.Issue{{Number: 7, Title: "fix: thing"}}, nil
	}
	hasWindow = func(string, string) (bool, error) { return false, nil }
	swapLabel = func(string, int, string, string) error { return nil }
	launch = func(model.RepoConfig, model.Issue, string, string) error { launched = true; return nil }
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
	ensureController = func(string, string) (bool, error) { t.Fatal("dry-run must not ensure/spawn"); return false, nil }
	controllerAlive = func() bool { return false }
	builtFor := ""
	controllerCmd = func(dir, _ string) ([]string, error) { builtFor = dir; return []string{"tmux", "new-session"}, nil }
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	listIssues = func(model.RepoConfig, string) ([]model.Issue, error) { return nil, nil }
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
		return map[string]bool{"komandant": true, "ip": true}, nil // fin, fb missing
	}
	var created []string
	createLabel = func(_ string, name string) error { created = append(created, name); return nil }
	listIssues = func(model.RepoConfig, string) ([]model.Issue, error) { return nil, nil }
	repoSlug = func(string) (string, error) { return "owner/repo", nil }
	if err := Run(baseCfg(repo), "/wd", true, false, quietLog()); err != nil {
		t.Fatal(err)
	}
	want := []string{"fin", "fb"}
	if !reflect.DeepEqual(created, want) {
		t.Fatalf("created = %v, want %v", created, want)
	}
}

func TestEnsureLabelsDryRunCreatesNothing(t *testing.T) {
	installSeams(t)
	repo := model.RepoConfig{Path: "/r", Session: "foo", Label: "komandant"}
	existingLabels = func(string) (map[string]bool, error) { return map[string]bool{}, nil }
	createLabel = func(string, string) error { t.Fatal("dry-run must not create labels"); return nil }
	listIssues = func(model.RepoConfig, string) ([]model.Issue, error) { return nil, nil }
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
