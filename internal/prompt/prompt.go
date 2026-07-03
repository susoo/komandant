package prompt

import (
	"fmt"
	"os"
	"strings"

	"github.com/susoo/komandant/internal/model"
)

const tmpl = `Run the /komandant-implement workflow.
args: {"issue": %d, "slug": "%s", "labels": {"in_progress": "%s", "in_review": "%s", "feedback": "%s"}, "audit_docs": %t}

Issue #%d of repo %s was opted into autonomous implementation. The workflow
owns the entire flow. Do not implement anything yourself outside the workflow.
`

func Render(issue model.Issue, slug string, labels map[string]string, auditDocs bool) string {
	return fmt.Sprintf(tmpl,
		issue.Number, slug, labels["in_progress"], labels["in_review"], labels["feedback"], auditDocs,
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

func WritePromptFile(issue model.Issue, slug string, labels map[string]string, auditDocs bool) (string, error) {
	f, err := os.CreateTemp("", fmt.Sprintf("komandant-issue-%d-*.txt", issue.Number))
	if err != nil {
		return "", err
	}
	return writeAndClose(f, Render(issue, slug, labels, auditDocs))
}

// writeAndClose writes content to f and closes it, removing the file on
// failure so no orphaned temp file survives an error.
func writeAndClose(f *os.File, content string) (string, error) {
	_, err := f.WriteString(content)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// BabysitParams feeds the babysitter seed prompt.
type BabysitParams struct {
	Issue     int
	Slug      string
	Branch    string
	PR        int
	PRURL     string
	Round     int
	MaxRounds int
	Reasons   string // human-readable, comma-joined
}

const babysitTmpl = `You are the komandant babysitter for PR #%d (%s) on branch %s of %s (issue #%d), round %d/%d.

The PR needs attention: %s.

You are in the PR's worktree. Do whichever of these apply:
- Failing CI: inspect with ` + "`gh pr checks` and `gh run view --log-failed`" + `, reproduce locally, fix, and run the repo's tests.
- CHANGES_REQUESTED / review comments: read them with ` + "`gh pr view --comments` and `gh api repos/%s/pulls/%d/comments`" + `, implement the requested changes, and reply to each thread.
- Merge conflicts: rebase onto the base branch (or merge it in), resolve, and run the tests afterwards.

When done, commit and push to the same branch.

Rules:
- NEVER merge or close the PR.
- Never touch issue labels — the daemon owns label transitions.
- Never weaken or delete tests or checks to make things green.
- If you are genuinely blocked on a human decision, comment on the PR explaining why, then stop.
`

func RenderBabysit(p BabysitParams) string {
	return fmt.Sprintf(babysitTmpl,
		p.PR, p.PRURL, p.Branch, p.Slug, p.Issue, p.Round, p.MaxRounds,
		p.Reasons,
		p.Slug, p.PR)
}

func WriteBabysitPromptFile(p BabysitParams) (string, error) {
	f, err := os.CreateTemp("", fmt.Sprintf("komandant-babysit-%d-*.txt", p.Issue))
	if err != nil {
		return "", err
	}
	return writeAndClose(f, RenderBabysit(p))
}
