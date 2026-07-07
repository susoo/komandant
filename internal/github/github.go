package github

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/susoo/komandant/internal/model"
)

// runCmd executes a command and returns stdout, stderr, and the run error.
// Overridable in tests.
var runCmd = func(dir string, args ...string) (string, string, error) {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

func run(dir string, args ...string) (string, error) {
	stdout, stderr, err := runCmd(dir, args...)
	if err != nil {
		return "", fmt.Errorf("command failed: %v\nargs: %v\ndir: %q\nstderr: %s",
			err, args, dir, strings.TrimSpace(stderr))
	}
	return stdout, nil
}

func RepoSlug(path string) (string, error) {
	out, err := run(path, "gh", "repo", "view", "--json", "nameWithOwner", "-q", ".nameWithOwner")
	if err != nil {
		return "", err
	}
	slug := strings.TrimSpace(out)
	if slug == "" {
		return "", fmt.Errorf("could not resolve GitHub repo for %s (no remote?)", path)
	}
	return slug, nil
}

// IssueListLimit caps every issue-list query. Callers must warn when a page
// comes back full — issues beyond the cap are silently absent.
const IssueListLimit = 100

// ListIssues returns issues carrying label in the given state ("open" or
// "all"). The in_review scan needs "all": merging a linked PR auto-closes its
// issue, and the finished transition must still see it.
func ListIssues(slug, label, state string) ([]model.Issue, error) {
	out, err := run("", "gh", "issue", "list",
		"-R", slug,
		"--label", label,
		"--state", state,
		"--limit", strconv.Itoa(IssueListLimit),
		"--json", "number,title",
	)
	if err != nil {
		return nil, err
	}
	var issues []model.Issue
	if err := json.Unmarshal([]byte(out), &issues); err != nil {
		return nil, fmt.Errorf("github: parse issue list: %w", err)
	}
	return issues, nil
}

// ListPRs returns all PRs (any state, newest first — gh's default order) whose
// head is branch.
func ListPRs(slug, branch string) ([]model.PRRef, error) {
	out, err := run("", "gh", "pr", "list",
		"-R", slug,
		"--head", branch,
		"--state", "all",
		"--json", "number,state",
		"--limit", "10",
	)
	if err != nil {
		return nil, err
	}
	var prs []model.PRRef
	if err := json.Unmarshal([]byte(out), &prs); err != nil {
		return nil, fmt.Errorf("github: parse pr list: %w", err)
	}
	return prs, nil
}

// ViewPR fetches the babysit-relevant state of one PR.
func ViewPR(slug string, number int) (*model.PRView, error) {
	out, err := run("", "gh", "pr", "view", fmt.Sprint(number),
		"-R", slug,
		"--json", "state,url,mergeable,mergeStateStatus,reviewDecision,statusCheckRollup,comments",
	)
	if err != nil {
		return nil, err
	}
	var view model.PRView
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		return nil, fmt.Errorf("github: parse pr view: %w", err)
	}
	return &view, nil
}

func CommentPR(slug string, number int, body string) error {
	_, err := run("", "gh", "pr", "comment", fmt.Sprint(number),
		"-R", slug,
		"--body", body,
	)
	return err
}

// ExistingLabels returns the set of label names defined in the repo.
func ExistingLabels(slug string) (map[string]bool, error) {
	out, err := run("", "gh", "label", "list",
		"-R", slug,
		"--limit", "999",
		"--json", "name",
		"-q", ".[].name",
	)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool)
	for _, line := range strings.Split(out, "\n") {
		if name := strings.TrimSpace(line); name != "" {
			set[name] = true
		}
	}
	return set, nil
}

// CreateLabel creates a label in the repo. It errors if the label already
// exists, so callers should only create labels known to be missing.
func CreateLabel(slug, name string) error {
	_, err := run("", "gh", "label", "create", name, "-R", slug)
	return err
}

func SwapLabel(slug string, number int, remove, add string) error {
	_, err := run("", "gh", "issue", "edit", fmt.Sprint(number),
		"-R", slug,
		"--remove-label", remove,
		"--add-label", add,
	)
	return err
}

func Comment(dir, slug string, number int, body string) error {
	_, err := run(dir, "gh", "issue", "comment", fmt.Sprint(number),
		"-R", slug,
		"--body", body,
	)
	return err
}
