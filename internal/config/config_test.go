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
	  "finished_label": "komandant-finished",
	  "feedback_label": "komandant-feedback-required",
	  "log_file": "~/.komandant/komandant.log",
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
	if len(cfg.Repos) != 1 || cfg.Repos[0].Session != "foo" {
		t.Fatalf("bad repos: %+v", cfg.Repos)
	}
	if cfg.Repos[0].Label != "komandant" {
		t.Fatalf("label should default to trigger_label, got %q", cfg.Repos[0].Label)
	}
}

func TestLoadLabelOverride(t *testing.T) {
	repo := gitRepo(t)
	j := `{
	  "poll_interval": 60, "trigger_label": "komandant",
	  "in_progress_label": "ip", "finished_label": "fin", "feedback_label": "fb",
	  "log_file": "x",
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
		"bad poll_interval": `{"poll_interval":0,"trigger_label":"k","in_progress_label":"ip","finished_label":"fin","feedback_label":"fb","log_file":"x","repos":[{"path":"` + repo + `","session":"s"}]}`,
		"missing label key":  `{"poll_interval":60,"in_progress_label":"ip","finished_label":"fin","feedback_label":"fb","log_file":"x","repos":[{"path":"` + repo + `","session":"s"}]}`,
		"empty repos":        `{"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","finished_label":"fin","feedback_label":"fb","log_file":"x","repos":[]}`,
		"missing path":       `{"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","finished_label":"fin","feedback_label":"fb","log_file":"x","repos":[{"session":"s"}]}`,
		"nonexistent path":   `{"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","finished_label":"fin","feedback_label":"fb","log_file":"x","repos":[{"path":"/no/such/dir","session":"s"}]}`,
		"not a git repo":     `{"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","finished_label":"fin","feedback_label":"fb","log_file":"x","repos":[{"path":"` + notGit + `","session":"s"}]}`,
		"unknown key":        `{"bogus":1,"poll_interval":60,"trigger_label":"k","in_progress_label":"ip","finished_label":"fin","feedback_label":"fb","log_file":"x","repos":[{"path":"` + repo + `","session":"s"}]}`,
	}
	for name, j := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writeConfig(t, j)); err == nil {
				t.Fatalf("expected error for %q, got nil", name)
			}
		})
	}
}
