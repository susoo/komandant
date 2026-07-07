package runner

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/susoo/komandant/internal/config"
	"github.com/susoo/komandant/internal/github"
	"github.com/susoo/komandant/internal/launcher"
	"github.com/susoo/komandant/internal/model"
	"github.com/susoo/komandant/internal/prompt"
)

// Swappable seams for testing.
var (
	repoSlug         = github.RepoSlug
	listIssues       = github.ListIssues
	swapLabel        = github.SwapLabel
	existingLabels   = github.ExistingLabels
	createLabel      = github.CreateLabel
	comment          = github.Comment
	listPRs          = github.ListPRs
	viewPR           = github.ViewPR
	commentPR        = github.CommentPR
	hasWindow        = launcher.HasWindow
	launch           = launcher.Launch
	writePrompt      = prompt.WritePromptFile
	buildCmd         = launcher.BuildCommand
	babysitCmd       = launcher.BabysitCommand
	launchBabysit    = launcher.LaunchBabysit
	reap             = launcher.Reap
	writeBabysit     = prompt.WriteBabysitPromptFile
	controllerAlive  = launcher.ControllerAlive
	ensureController = launcher.EnsureController
	controllerCmd    = launcher.ControllerSpawnCmd
	checkWorkflow    = workflowInstalled
	now              = time.Now
)

// workflowInstalled fails startup when the worker workflow is absent from
// ~/.claude/workflows — otherwise every launched worker would fail opaquely
// after the claim swap.
func workflowInstalled() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := filepath.Join(home, ".claude", "workflows", "komandant-implement.js")
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("worker workflow missing at %s — run /komandant:setup to install it", path)
	}
	return nil
}

func Run(cfg *config.Config, controllerDir string, once, dryRun bool, log *slog.Logger) error {
	if err := checkWorkflow(); err != nil {
		return err
	}
	slugs := make(map[string]string, len(cfg.Repos))
	for _, repo := range cfg.Repos {
		slug, err := repoSlug(repo.Path)
		if err != nil {
			return err
		}
		slugs[repo.Path] = slug
		if err := ensureLabels(cfg, repo, slug, dryRun, log); err != nil {
			return err
		}
	}
	controllerCtx := prompt.ControllerContext(cfg.Repos, slugs)
	for {
		runController(cfg, controllerDir, controllerCtx, dryRun, log)
		log.Info("poll cycle start", "repos", len(cfg.Repos))
		for _, repo := range cfg.Repos {
			processRepo(cfg, repo, slugs[repo.Path], dryRun, log)
			processReviews(cfg, repo, slugs[repo.Path], dryRun, log)
		}
		if once {
			return nil
		}
		time.Sleep(time.Duration(cfg.PollInterval) * time.Second)
	}
}

// ensureLabels creates any of the repo's five workflow labels (trigger,
// in_progress, in_review, finished, feedback) that are missing on GitHub. Run
// once at startup. In dry-run it only logs what it would create.
func ensureLabels(cfg *config.Config, repo model.RepoConfig, slug string, dryRun bool, log *slog.Logger) error {
	existing, err := existingLabels(slug)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, name := range []string{repo.Label, cfg.InProgressLabel, cfg.InReviewLabel, cfg.FinishedLabel, cfg.FeedbackLabel} {
		if seen[name] || existing[name] {
			seen[name] = true
			continue
		}
		seen[name] = true
		if dryRun {
			log.Info("DRY RUN would create label", "slug", slug, "label", name)
			continue
		}
		if err := createLabel(slug, name); err != nil {
			return err
		}
		log.Info("created label", "slug", slug, "label", name)
	}
	return nil
}

// runController keeps the remote-control controller claude alive. A failure is
// logged but never blocks issue polling — the controller is auxiliary.
func runController(cfg *config.Config, workdir, appendPrompt string, dryRun bool, log *slog.Logger) {
	if dryRun {
		if !controllerAlive() {
			cmd, err := controllerCmd(workdir, appendPrompt, cfg.ControllerEffort, cfg.ControllerModel)
			if err != nil {
				log.Error("controller dry-run probe failed", "err", err)
				return
			}
			log.Info("DRY RUN controller spawn", "cmd", strings.Join(cmd, " "))
		}
		return
	}
	spawned, err := ensureController(workdir, appendPrompt, cfg.ControllerEffort, cfg.ControllerModel)
	if err != nil {
		log.Error("controller ensure failed", "err", err)
		return
	}
	if spawned {
		log.Info("controller spawned", "session", launcher.ControllerSession)
	}
}

func processRepo(cfg *config.Config, repo model.RepoConfig, slug string, dryRun bool, log *slog.Logger) {
	issues, err := listIssues(slug, repo.Label, "open")
	if err != nil {
		log.Error("poll failed for repo", "path", repo.Path, "err", err)
		return
	}
	if len(issues) == github.IssueListLimit {
		log.Warn("issue list hit the fetch cap, some labelled issues are invisible",
			"slug", slug, "label", repo.Label, "limit", github.IssueListLimit)
	}
	log.Info("labelled issues", "slug", slug, "count", len(issues))
	for _, issue := range issues {
		processIssue(cfg, repo, slug, issue, dryRun, log)
	}
}

func processIssue(cfg *config.Config, repo model.RepoConfig, slug string, issue model.Issue, dryRun bool, log *slog.Logger) {
	branch, err := launcher.BranchName(issue)
	if err != nil {
		badTitle(cfg, repo, slug, issue, err, dryRun, log)
		return
	}
	labels := map[string]string{
		"in_progress": cfg.InProgressLabel,
		"in_review":   cfg.InReviewLabel,
		"feedback":    cfg.FeedbackLabel,
	}

	exists, err := hasWindow(repo.Session, branch)
	if err != nil {
		log.Error("window check failed, skipping issue", "slug", slug, "issue", issue.Number, "err", err)
		return
	}
	if exists {
		log.Info("window already exists, skipping", "slug", slug, "issue", issue.Number, "window", branch)
		return
	}

	if dryRun {
		log.Info("DRY RUN",
			"slug", slug, "issue", issue.Number,
			"swap", repo.Label+" -> "+cfg.InProgressLabel,
			"cmd", strings.Join(buildCmd(repo, issue, branch, "<prompt-file>", cfg.WorkerEffort, cfg.WorkerModel), " "))
		return
	}

	if err := swapLabel(slug, issue.Number, repo.Label, cfg.InProgressLabel); err != nil {
		log.Error("claim failed, skipping issue", "slug", slug, "issue", issue.Number, "err", err)
		return
	}
	log.Info("claimed", "slug", slug, "issue", issue.Number, "swap", repo.Label+" -> "+cfg.InProgressLabel)

	promptFile, err := writePrompt(issue, slug, labels, cfg.AuditDocs)
	if err == nil {
		if err = launch(repo, issue, branch, promptFile, cfg.WorkerEffort, cfg.WorkerModel); err != nil {
			// The launched worker never ran `cat ...; rm -f ...`, so the prompt
			// file is orphaned; remove it here.
			if rmErr := os.Remove(promptFile); rmErr != nil {
				log.Error("prompt file cleanup failed", "slug", slug, "issue", issue.Number, "err", rmErr)
			}
		}
	}
	if err != nil {
		log.Error("claim follow-up failed (prompt or launch), reverting claim", "slug", slug, "issue", issue.Number, "err", err)
		if rerr := swapLabel(slug, issue.Number, cfg.InProgressLabel, repo.Label); rerr != nil {
			log.Error("revert failed", "slug", slug, "issue", issue.Number, "err", rerr)
		}
		return
	}
	log.Info("launched worker", "slug", slug, "issue", issue.Number, "session", repo.Session, "window", branch)
}

// badTitle handles a trigger-labeled issue whose title cannot yield a branch:
// tell the author how to fix it, then park the issue under the feedback label.
// The comment must land before the swap — without it the issue would silently
// vanish from the trigger scan.
func badTitle(cfg *config.Config, repo model.RepoConfig, slug string, issue model.Issue, titleErr error, dryRun bool, log *slog.Logger) {
	if dryRun {
		log.Info("DRY RUN would comment on non-conventional title and swap",
			"slug", slug, "issue", issue.Number,
			"swap", repo.Label+" -> "+cfg.FeedbackLabel, "err", titleErr)
		return
	}
	body := fmt.Sprintf("komandant can't derive a branch from this issue's title: %v\n\n"+
		"Retitle the issue in conventional-commit form `<type>: <description>` "+
		"(e.g. `feat: add OAuth login`), then re-apply the `%s` label. "+
		"The /komandant:issue skill drafts issues in the required shape.",
		titleErr, repo.Label)
	if err := comment("", slug, issue.Number, body); err != nil {
		log.Error("bad-title comment failed, skipping swap", "slug", slug, "issue", issue.Number, "err", err)
		return
	}
	if err := swapLabel(slug, issue.Number, repo.Label, cfg.FeedbackLabel); err != nil {
		log.Error("bad-title swap failed", "slug", slug, "issue", issue.Number, "err", err)
		return
	}
	log.Info("non-conventional title, parked for feedback", "slug", slug, "issue", issue.Number,
		"swap", repo.Label+" -> "+cfg.FeedbackLabel)
}
