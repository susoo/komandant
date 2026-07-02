package runner

import (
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

// Swappable seams for testing.
var (
	repoSlug         = github.RepoSlug
	listIssues       = github.ListIssues
	swapLabel        = github.SwapLabel
	existingLabels   = github.ExistingLabels
	createLabel      = github.CreateLabel
	hasWindow        = launcher.HasWindow
	launch           = launcher.Launch
	writePrompt      = prompt.WritePromptFile
	buildCmd         = launcher.BuildCommand
	controllerAlive  = launcher.ControllerAlive
	ensureController = launcher.EnsureController
	controllerCmd    = launcher.ControllerSpawnCmd
)

func Run(cfg *config.Config, controllerDir string, once, dryRun bool, log *slog.Logger) error {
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
		runController(controllerDir, controllerCtx, dryRun, log)
		log.Info("poll cycle start", "repos", len(cfg.Repos))
		for _, repo := range cfg.Repos {
			processRepo(cfg, repo, slugs[repo.Path], dryRun, log)
		}
		if once {
			return nil
		}
		time.Sleep(time.Duration(cfg.PollInterval) * time.Second)
	}
}

// ensureLabels creates any of the repo's four workflow labels (trigger,
// in_progress, finished, feedback) that are missing on GitHub. Run once at
// startup. In dry-run it only logs what it would create.
func ensureLabels(cfg *config.Config, repo model.RepoConfig, slug string, dryRun bool, log *slog.Logger) error {
	existing, err := existingLabels(slug)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, name := range []string{repo.Label, cfg.InProgressLabel, cfg.FinishedLabel, cfg.FeedbackLabel} {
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
func runController(workdir, appendPrompt string, dryRun bool, log *slog.Logger) {
	if dryRun {
		if !controllerAlive() {
			cmd, err := controllerCmd(workdir, appendPrompt)
			if err != nil {
				log.Error("controller dry-run probe failed", "err", err)
				return
			}
			log.Info("DRY RUN controller spawn", "cmd", strings.Join(cmd, " "))
		}
		return
	}
	spawned, err := ensureController(workdir, appendPrompt)
	if err != nil {
		log.Error("controller ensure failed", "err", err)
		return
	}
	if spawned {
		log.Info("controller spawned", "session", launcher.ControllerSession)
	}
}

func processRepo(cfg *config.Config, repo model.RepoConfig, slug string, dryRun bool, log *slog.Logger) {
	issues, err := listIssues(repo, slug)
	if err != nil {
		log.Error("poll failed for repo", "path", repo.Path, "err", err)
		return
	}
	log.Info("labelled issues", "slug", slug, "count", len(issues))
	for _, issue := range issues {
		processIssue(cfg, repo, slug, issue, dryRun, log)
	}
}

func processIssue(cfg *config.Config, repo model.RepoConfig, slug string, issue model.Issue, dryRun bool, log *slog.Logger) {
	branch, err := launcher.BranchName(issue)
	if err != nil {
		log.Error("branch derivation failed, skipping issue", "slug", slug, "issue", issue.Number, "err", err)
		return
	}
	labels := map[string]string{
		"in_progress": cfg.InProgressLabel,
		"finished":    cfg.FinishedLabel,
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
		promptFile, err := writePrompt(issue, slug, labels)
		if err != nil {
			log.Error("dry-run prompt render failed", "slug", slug, "issue", issue.Number, "err", err)
			return
		}
		defer os.Remove(promptFile)
		log.Info("DRY RUN",
			"slug", slug, "issue", issue.Number,
			"swap", repo.Label+" -> "+cfg.InProgressLabel,
			"cmd", strings.Join(buildCmd(repo, issue, branch, promptFile), " "))
		return
	}

	if err := swapLabel(slug, issue.Number, repo.Label, cfg.InProgressLabel); err != nil {
		log.Error("claim failed, skipping issue", "slug", slug, "issue", issue.Number, "err", err)
		return
	}
	log.Info("claimed", "slug", slug, "issue", issue.Number, "swap", repo.Label+" -> "+cfg.InProgressLabel)

	promptFile, err := writePrompt(issue, slug, labels)
	if err == nil {
		err = launch(repo, issue, branch, promptFile)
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
