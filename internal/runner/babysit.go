package runner

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/susoo/komandant/internal/config"
	"github.com/susoo/komandant/internal/github"
	"github.com/susoo/komandant/internal/launcher"
	"github.com/susoo/komandant/internal/model"
	"github.com/susoo/komandant/internal/prompt"
)

// babysitMarkerPrefix opens every babysit claim comment on a PR; counting
// comments with this prefix yields the rounds already spent (GitHub is the
// only state).
const babysitMarkerPrefix = "**komandant babysit** round "

// processReviews is the second scan per poll cycle: every issue carrying the
// in_review label gets its PR checked and, when actionable, babysat. The scan
// includes closed issues — merging a linked PR auto-closes its issue, and the
// finished transition (swap + reap) must still fire for it.
func processReviews(cfg *config.Config, repo model.RepoConfig, slug string, dryRun bool, log *slog.Logger) {
	issues, err := listIssues(slug, cfg.InReviewLabel, "all")
	if err != nil {
		log.Error("in-review poll failed for repo", "path", repo.Path, "err", err)
		return
	}
	if len(issues) == github.IssueListLimit {
		log.Warn("issue list hit the fetch cap, some in-review issues are invisible",
			"slug", slug, "label", cfg.InReviewLabel, "limit", github.IssueListLimit)
	}
	log.Info("in-review issues", "slug", slug, "count", len(issues))
	for _, issue := range issues {
		babysitIssue(cfg, repo, slug, issue, dryRun, log)
	}
}

func babysitIssue(cfg *config.Config, repo model.RepoConfig, slug string, issue model.Issue, dryRun bool, log *slog.Logger) {
	branch, err := launcher.BranchName(issue)
	if err != nil {
		parkReview(cfg, slug, issue,
			fmt.Sprintf("komandant can't derive the PR branch from this issue's title anymore: %v\n\n"+
				"A human needs to reconcile the title with the open PR.", err),
			dryRun, log)
		return
	}
	prs, err := listPRs(slug, branch)
	if err != nil {
		log.Error("PR list failed, skipping issue", "slug", slug, "issue", issue.Number, "err", err)
		return
	}
	pr := pickPR(prs)
	if pr == nil {
		parkReview(cfg, slug, issue,
			fmt.Sprintf("komandant found no PR for branch `%s`; a human needs to investigate.", branch),
			dryRun, log)
		return
	}
	view, err := viewPR(slug, pr.Number)
	if err != nil {
		log.Error("PR view failed, skipping issue", "slug", slug, "issue", issue.Number, "pr", pr.Number, "err", err)
		return
	}
	switch view.State {
	case "MERGED":
		finishIssue(cfg, repo, slug, issue, branch, dryRun, log)
	case "CLOSED":
		parkReview(cfg, slug, issue,
			fmt.Sprintf("PR #%d (%s) was closed without merging; a human needs to decide next steps.",
				pr.Number, view.URL),
			dryRun, log)
	case "OPEN":
		babysitOpenPR(cfg, repo, slug, issue, branch, pr.Number, view, dryRun, log)
	default:
		log.Error("unknown PR state, skipping issue", "slug", slug, "issue", issue.Number,
			"pr", pr.Number, "state", view.State)
	}
}

// pickPR prefers an OPEN PR, else the newest MERGED, else the newest CLOSED.
// gh pr list returns newest first, so the first match per state is the newest.
func pickPR(prs []model.PRRef) *model.PRRef {
	for _, state := range []string{"OPEN", "MERGED", "CLOSED"} {
		for i := range prs {
			if prs[i].State == state {
				return &prs[i]
			}
		}
	}
	return nil
}

// parkReview comments on the issue, then swaps in_review -> feedback. The
// comment must land before the swap — without it the issue would silently
// vanish from the in-review scan. A failed comment skips the swap so the next
// poll retries.
func parkReview(cfg *config.Config, slug string, issue model.Issue, body string, dryRun bool, log *slog.Logger) {
	if dryRun {
		log.Info("DRY RUN would comment on issue and swap",
			"slug", slug, "issue", issue.Number,
			"swap", cfg.InReviewLabel+" -> "+cfg.FeedbackLabel, "comment", body)
		return
	}
	if err := comment("", slug, issue.Number, body); err != nil {
		log.Error("park comment failed, skipping swap", "slug", slug, "issue", issue.Number, "err", err)
		return
	}
	if err := swapLabel(slug, issue.Number, cfg.InReviewLabel, cfg.FeedbackLabel); err != nil {
		log.Error("park swap failed", "slug", slug, "issue", issue.Number, "err", err)
		return
	}
	log.Info("parked for feedback", "slug", slug, "issue", issue.Number,
		"swap", cfg.InReviewLabel+" -> "+cfg.FeedbackLabel)
}

// finishIssue handles a merged PR: swap in_review -> finished, then reap the
// window/worktree/branch. Reaping only runs after a successful swap so a
// failed swap retries the whole merged path next poll.
func finishIssue(cfg *config.Config, repo model.RepoConfig, slug string, issue model.Issue, branch string, dryRun bool, log *slog.Logger) {
	if dryRun {
		log.Info("DRY RUN would swap and reap", "slug", slug, "issue", issue.Number,
			"swap", cfg.InReviewLabel+" -> "+cfg.FinishedLabel, "branch", branch)
		return
	}
	if err := swapLabel(slug, issue.Number, cfg.InReviewLabel, cfg.FinishedLabel); err != nil {
		log.Error("finish swap failed, skipping reap", "slug", slug, "issue", issue.Number, "err", err)
		return
	}
	log.Info("PR merged, finished", "slug", slug, "issue", issue.Number,
		"swap", cfg.InReviewLabel+" -> "+cfg.FinishedLabel)
	reap(repo, branch, log)
}

// assess derives the babysit decision inputs from a PR view.
func assess(v *model.PRView) (actionable bool, reasons []string) {
	pending, failing := false, false
	for _, node := range v.StatusCheckRollup {
		// A node with a non-empty State is a legacy StatusContext (SUCCESS is
		// settled-ok); the rest are CheckRuns judged by status/conclusion.
		if node.State != "" {
			switch node.State {
			case "PENDING", "EXPECTED":
				pending = true
			case "FAILURE", "ERROR":
				failing = true
			}
			continue
		}
		if node.Status != "COMPLETED" || node.Conclusion == "" {
			pending = true
		}
		switch node.Conclusion {
		case "FAILURE", "TIMED_OUT", "STARTUP_FAILURE", "ERROR":
			failing = true
		}
	}
	changes := v.ReviewDecision == "CHANGES_REQUESTED"
	conflicts := v.Mergeable == "CONFLICTING" || v.MergeStateStatus == "DIRTY"
	if failing {
		reasons = append(reasons, "failing checks")
	}
	if changes {
		reasons = append(reasons, "changes requested")
	}
	if conflicts {
		reasons = append(reasons, "merge conflicts")
	}
	// Failing checks only count once the rollup settled — a red check may
	// still be superseded by a re-run in flight.
	return (failing && !pending) || changes || conflicts, reasons
}

// countMarkers returns how many babysit rounds the PR has burned and when the
// newest one was claimed.
func countMarkers(comments []model.PRComment) (int, time.Time) {
	n, newest := 0, time.Time{}
	for _, c := range comments {
		if !strings.HasPrefix(c.Body, babysitMarkerPrefix) {
			continue
		}
		n++
		if c.CreatedAt.After(newest) {
			newest = c.CreatedAt
		}
	}
	return n, newest
}

func babysitOpenPR(cfg *config.Config, repo model.RepoConfig, slug string, issue model.Issue, branch string, prNumber int, view *model.PRView, dryRun bool, log *slog.Logger) {
	actionable, reasons := assess(view)
	if !actionable {
		log.Info("PR not actionable, waiting", "slug", slug, "issue", issue.Number, "pr", prNumber)
		return
	}
	reasonsStr := strings.Join(reasons, ", ")
	rounds, newest := countMarkers(view.Comments)
	cooldown := time.Duration(cfg.BabysitCooldownMinutes) * time.Minute
	if rounds > 0 && now().Sub(newest) < cooldown {
		// A babysitter is presumably still working; the cooldown also covers
		// dead babysitters — retry after it lapses. Checked before the round
		// budget so the final round gets its full cooldown before parking.
		log.Info("babysit cooldown active, waiting", "slug", slug, "issue", issue.Number,
			"pr", prNumber, "newest_marker", newest)
		return
	}
	if rounds >= cfg.BabysitMaxRounds {
		parkReview(cfg, slug, issue,
			fmt.Sprintf("komandant babysit budget exhausted (%d/%d rounds); needs a human: %s",
				rounds, cfg.BabysitMaxRounds, reasonsStr),
			dryRun, log)
		return
	}
	round := rounds + 1
	if dryRun {
		cmd, err := babysitCmd(repo, issue.Number, branch, "<prompt-file>", cfg.BabysitEffort, cfg.BabysitModel)
		if err != nil {
			log.Error("babysit dry-run probe failed", "slug", slug, "issue", issue.Number, "err", err)
			return
		}
		log.Info("DRY RUN would claim babysit round and spawn",
			"slug", slug, "issue", issue.Number, "pr", prNumber,
			"round", fmt.Sprintf("%d/%d", round, cfg.BabysitMaxRounds),
			"reasons", reasonsStr, "cmd", strings.Join(cmd, " "))
		return
	}
	marker := babysitMarkerPrefix + fmt.Sprintf("%d/%d: %s", round, cfg.BabysitMaxRounds, reasonsStr)
	if err := commentPR(slug, prNumber, marker); err != nil {
		log.Error("babysit claim failed, skipping issue", "slug", slug, "issue", issue.Number,
			"pr", prNumber, "err", err)
		return
	}
	log.Info("claimed babysit round", "slug", slug, "issue", issue.Number, "pr", prNumber,
		"round", fmt.Sprintf("%d/%d", round, cfg.BabysitMaxRounds), "reasons", reasonsStr)

	promptFile, err := writeBabysit(prompt.BabysitParams{
		Issue: issue.Number, Slug: slug, Branch: branch,
		PR: prNumber, PRURL: view.URL,
		Round: round, MaxRounds: cfg.BabysitMaxRounds, Reasons: reasonsStr,
	})
	if err == nil {
		if err = launchBabysit(repo, issue.Number, branch, promptFile, cfg.BabysitEffort, cfg.BabysitModel); err != nil {
			// The launched babysitter never ran `cat ...; rm -f ...`, so the
			// prompt file is orphaned; remove it here.
			if rmErr := os.Remove(promptFile); rmErr != nil {
				log.Error("prompt file cleanup failed", "slug", slug, "issue", issue.Number, "err", rmErr)
			}
		}
	}
	if err != nil {
		// The burned round is the marker comment — monotonic, no revert.
		log.Error("babysit spawn failed", "slug", slug, "issue", issue.Number, "pr", prNumber, "err", err)
		return
	}
	log.Info("launched babysitter", "slug", slug, "issue", issue.Number, "pr", prNumber,
		"session", repo.Session, "window", branch)
}
