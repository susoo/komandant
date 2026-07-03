package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/susoo/komandant/internal/model"
)

type Config struct {
	PollInterval           int                `json:"poll_interval"`
	TriggerLabel           string             `json:"trigger_label"`
	InProgressLabel        string             `json:"in_progress_label"`
	InReviewLabel          string             `json:"in_review_label"`
	FinishedLabel          string             `json:"finished_label"`
	FeedbackLabel          string             `json:"feedback_label"`
	LogFile                string             `json:"log_file"`
	BabysitMaxRounds       int                `json:"babysit_max_rounds"`
	BabysitCooldownMinutes int                `json:"babysit_cooldown_minutes"`
	AuditDocs              bool               `json:"audit_docs"`
	ControllerEffort       string             `json:"controller_effort"`
	ControllerModel        string             `json:"controller_model"`
	WorkerEffort           string             `json:"worker_effort"`
	WorkerModel            string             `json:"worker_model"`
	BabysitEffort          string             `json:"babysit_effort"`
	BabysitModel           string             `json:"babysit_model"`
	Repos                  []model.RepoConfig `json:"repos"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	if c.PollInterval <= 0 {
		return fmt.Errorf("config: poll_interval must be a positive int, got %d", c.PollInterval)
	}
	if c.BabysitMaxRounds <= 0 {
		return fmt.Errorf("config: babysit_max_rounds must be a positive int, got %d", c.BabysitMaxRounds)
	}
	if c.BabysitCooldownMinutes <= 0 {
		return fmt.Errorf("config: babysit_cooldown_minutes must be a positive int, got %d", c.BabysitCooldownMinutes)
	}
	for _, val := range []struct {
		k, v string
	}{
		{"trigger_label", c.TriggerLabel},
		{"in_progress_label", c.InProgressLabel},
		{"in_review_label", c.InReviewLabel},
		{"finished_label", c.FinishedLabel},
		{"feedback_label", c.FeedbackLabel},
		{"log_file", c.LogFile},
	} {
		if val.v == "" {
			return fmt.Errorf("config: missing required key %q", val.k)
		}
	}
	if len(c.Repos) == 0 {
		return fmt.Errorf("config: at least one repo is required")
	}
	for i := range c.Repos {
		r := &c.Repos[i]
		if r.Path == "" {
			return fmt.Errorf("config: repo #%d missing 'path'", i)
		}
		if r.Session == "" {
			return fmt.Errorf("config: repo #%d missing 'session'", i)
		}
		if r.Session == "komandant" {
			return fmt.Errorf("config: repo #%d session \"komandant\" is reserved for the controller", i)
		}
		info, err := os.Stat(r.Path)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("config: repo path does not exist: %s", r.Path)
		}
		if _, err := os.Stat(filepath.Join(r.Path, ".git")); err != nil {
			return fmt.Errorf("config: repo path is not a git repo (no .git): %s", r.Path)
		}
		if r.Label == "" {
			r.Label = c.TriggerLabel
		}
	}
	return nil
}
