package prompt

import (
	"fmt"
	"os"
	"strings"

	"github.com/susoo/komandant/internal/model"
)

const tmpl = `Run the /komandant-implement workflow.
args: {"issue": %d, "slug": "%s", "labels": {"in_progress": "%s", "finished": "%s", "feedback": "%s"}}

This GitHub issue (#%d, repo %s) was opted into autonomous
implementation. The workflow owns the entire flow — spec, plan, TDD
implementation, the issue's Evaluation/Tests checklist, opening the PR, and the
terminal label swap (in_progress -> finished on success, in_progress -> feedback
on early stop). Do not implement anything yourself outside the workflow.
`

func Render(issue model.Issue, slug string, labels map[string]string) string {
	return fmt.Sprintf(tmpl,
		issue.Number, slug, labels["in_progress"], labels["finished"], labels["feedback"],
		issue.Number, slug)
}

// ControllerContext renders the managed repos injected into the controller's
// prompt at spawn — GitHub slug, tmux session, and local path per repo — so it
// needn't read config.json or re-resolve slugs each session. Returns "" for no
// repos (the caller then omits --append-system-prompt).
func ControllerContext(repos []model.RepoConfig, slugs map[string]string) string {
	if len(repos) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Managed repos (komandant config):\n")
	for _, r := range repos {
		fmt.Fprintf(&b, "- %s — session %q — %s\n", slugs[r.Path], r.Session, r.Path)
	}
	return strings.TrimRight(b.String(), "\n")
}

func WritePromptFile(issue model.Issue, slug string, labels map[string]string) (string, error) {
	f, err := os.CreateTemp("", fmt.Sprintf("komandant-issue-%d-*.txt", issue.Number))
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.WriteString(Render(issue, slug, labels)); err != nil {
		return "", err
	}
	return f.Name(), nil
}
