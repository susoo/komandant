package prompt

import (
	"fmt"
	"os"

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
