package model

type RepoConfig struct {
	Path    string `json:"path"`    // local clone; worktree base + source of the GitHub slug
	Session string `json:"session"` // existing tmux session name
	Label   string `json:"label"`   // resolved trigger label (per-repo override or global default)
}

type Issue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	URL    string `json:"url"`
}
