package model

import "time"

type RepoConfig struct {
	Path    string `json:"path"`    // local clone; worktree base + source of the GitHub slug
	Session string `json:"session"` // existing tmux session name
	Label   string `json:"label"`   // resolved trigger label (per-repo override or global default)
}

type Issue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// PRRef is one row of `gh pr list --json number,state`.
type PRRef struct {
	Number int    `json:"number"`
	State  string `json:"state"` // OPEN | MERGED | CLOSED
}

// PRComment is one entry of a PR's `--json comments`.
type PRComment struct {
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

// RollupNode is one status-check context of `--json statusCheckRollup`. The
// rollup mixes two node shapes: CheckRun carries status/conclusion, legacy
// StatusContext (classic commit-status CI like Jenkins/codecov/CLA bots)
// carries only state.
type RollupNode struct {
	Status     string `json:"status"`     // CheckRun: e.g. COMPLETED, IN_PROGRESS
	Conclusion string `json:"conclusion"` // CheckRun: e.g. SUCCESS, FAILURE; empty while running
	State      string `json:"state"`      // StatusContext: e.g. SUCCESS, FAILURE, PENDING
}

// PRView is the babysit-relevant slice of `gh pr view --json ...`.
type PRView struct {
	State             string       `json:"state"` // OPEN | MERGED | CLOSED
	URL               string       `json:"url"`
	Mergeable         string       `json:"mergeable"`        // MERGEABLE | CONFLICTING | UNKNOWN
	MergeStateStatus  string       `json:"mergeStateStatus"` // e.g. CLEAN, DIRTY, BLOCKED
	ReviewDecision    string       `json:"reviewDecision"`   // e.g. CHANGES_REQUESTED, APPROVED, ""
	StatusCheckRollup []RollupNode `json:"statusCheckRollup"`
	Comments          []PRComment  `json:"comments"`
}
