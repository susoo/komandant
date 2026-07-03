package config

import (
	"os"
	"path/filepath"
	"testing"
)

// writeConfig writes JSON to a temp file and returns its path.
func writeConfig(t *testing.T, json string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(json), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// gitRepo makes a dir containing a .git entry and returns its path.
func gitRepo(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, ".git"), []byte("gitdir"), 0o600); err != nil {
		t.Fatal(err)
	}
	return d
}

func validJSON(repoPath string) string {
	return `{
	  "poll_interval": 60,
	  "trigger_label": "komandant",
	  "in_progress_label": "komandant-in-progress",
	  "in_review_label": "komandant-in-review",
	  "finished_label": "komandant-finished",
	  "feedback_label": "komandant-feedback-required",
	  "log_file": "~/.komandant/komandant.log",
	  "babysit_max_rounds": 3,
	  "babysit_cooldown_minutes": 45,
	  "repos": [{ "path": "` + repoPath + `", "session": "foo" }]
	}`
}

func TestLoadValid(t *testing.T) {
	repo := gitRepo(t)
	cfg, err := Load(writeConfig(t, validJSON(repo)))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.PollInterval != 60 || cfg.TriggerLabel != "komandant" {
		t.Fatalf("bad top-level fields: %+v", cfg)
	}
	if cfg.InReviewLabel != "komandant-in-review" || cfg.BabysitMaxRounds != 3 || cfg.BabysitCooldownMinutes != 45 {
		t.Fatalf("bad babysit fields: %+v", cfg)
	}
	if cfg.AuditDocs || cfg.ControllerEffort != "" || cfg.WorkerModel != "" {
		t.Fatalf("optional knobs should zero-default: %+v", cfg)
	}
	if len(cfg.Repos) != 1 || cfg.Repos[0].Session != "foo" {
		t.Fatalf("bad repos: %+v", cfg.Repos)
	}
	if cfg.Repos[0].Label != "komandant" {
		t.Fatalf("label should default to trigger_label, got %q", cfg.Repos[0].Label)
	}
}

func TestLoadOptionalKnobs(t *testing.T) {
	repo := gitRepo(t)
	j := `{
	  "poll_interval": 60, "trigger_label": "k",
	  "in_progress_label": "ip", "in_review_label": "ir", "finished_label": "fin", "feedback_label": "fb",
	  "log_file": "x", "babysit_max_rounds": 2, "babysit_cooldown_minutes": 10,
	  "audit_docs": true,
	  "controller_effort": "medium", "controller_model": "opus",
	  "worker_effort": "high", "worker_model": "sonnet",
	  "babysit_effort": "low", "babysit_model": "haiku",
	  "repos": [{ "path": "` + repo + `", "session": "foo" }]
	}`
	cfg, err := Load(writeConfig(t, j))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.AuditDocs {
		t.Fatal("audit_docs not honored")
	}
	if cfg.ControllerEffort != "medium" || cfg.ControllerModel != "opus" ||
		cfg.WorkerEffort != "high" || cfg.WorkerModel != "sonnet" ||
		cfg.BabysitEffort != "low" || cfg.BabysitModel != "haiku" {
		t.Fatalf("effort/model knobs wrong: %+v", cfg)
	}
}

func TestLoadLabelOverride(t *testing.T) {
	repo := gitRepo(t)
	j := `{
	  "poll_interval": 60, "trigger_label": "komandant",
	  "in_progress_label": "ip", "in_review_label": "ir", "finished_label": "fin", "feedback_label": "fb",
	  "log_file": "x", "babysit_max_rounds": 3, "babysit_cooldown_minutes": 45,
	  "repos": [{ "path": "` + repo + `", "session": "foo", "label": "ai-fix" }]
	}`
	cfg, err := Load(writeConfig(t, j))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Repos[0].Label != "ai-fix" {
		t.Fatalf("override not honored, got %q", cfg.Repos[0].Label)
	}
}

func TestLoadRejects(t *testing.T) {
	repo := gitRepo(t)
	notGit := t.TempDir() // dir without .git
	cases := map[string]string{
		"bad poll_interval":            `{"poll_interval":0,"trigger_label":"k","in_progress_label":"ip","in_review_label":"ir","finished_label":"fin","feedback_label":"fb","log_file":"x","babysit_max_rounds":3,"babysit_cooldown_minutes":45,"repos":[{"path":"` + repo + `","session":"s"}]}`,
		"missing label key":            `{"poll_interval":60,"in_progress_label":"ip","in_review_label":"ir","finished_label":"fin","feedback_label":"fb","log_file":"x","babysit_max_rounds":3,"babysit_cooldown_minutes":45,"repos":[{"path":"` + repo + `","session":"s"}]}`,
		"missing in_review_label":      `{"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","finished_label":"fin","feedback_label":"fb","log_file":"x","babysit_max_rounds":3,"babysit_cooldown_minutes":45,"repos":[{"path":"` + repo + `","session":"s"}]}`,
		"bad babysit_max_rounds":       `{"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","in_review_label":"ir","finished_label":"fin","feedback_label":"fb","log_file":"x","babysit_max_rounds":0,"babysit_cooldown_minutes":45,"repos":[{"path":"` + repo + `","session":"s"}]}`,
		"bad babysit_cooldown_minutes": `{"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","in_review_label":"ir","finished_label":"fin","feedback_label":"fb","log_file":"x","babysit_max_rounds":3,"babysit_cooldown_minutes":0,"repos":[{"path":"` + repo + `","session":"s"}]}`,
		"reserved session":             `{"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","in_review_label":"ir","finished_label":"fin","feedback_label":"fb","log_file":"x","babysit_max_rounds":3,"babysit_cooldown_minutes":45,"repos":[{"path":"` + repo + `","session":"komandant"}]}`,
		"empty repos":                  `{"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","in_review_label":"ir","finished_label":"fin","feedback_label":"fb","log_file":"x","babysit_max_rounds":3,"babysit_cooldown_minutes":45,"repos":[]}`,
		"missing path":                 `{"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","in_review_label":"ir","finished_label":"fin","feedback_label":"fb","log_file":"x","babysit_max_rounds":3,"babysit_cooldown_minutes":45,"repos":[{"session":"s"}]}`,
		"nonexistent path":             `{"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","in_review_label":"ir","finished_label":"fin","feedback_label":"fb","log_file":"x","babysit_max_rounds":3,"babysit_cooldown_minutes":45,"repos":[{"path":"/no/such/dir","session":"s"}]}`,
		"not a git repo":               `{"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","in_review_label":"ir","finished_label":"fin","feedback_label":"fb","log_file":"x","babysit_max_rounds":3,"babysit_cooldown_minutes":45,"repos":[{"path":"` + notGit + `","session":"s"}]}`,
		"unknown key":                  `{"bogus":1,"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","in_review_label":"ir","finished_label":"fin","feedback_label":"fb","log_file":"x","babysit_max_rounds":3,"babysit_cooldown_minutes":45,"repos":[{"path":"` + repo + `","session":"s"}]}`,
	}
	for name, j := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writeConfig(t, j)); err == nil {
				t.Fatalf("expected error for %q, got nil", name)
			}
		})
	}
}
