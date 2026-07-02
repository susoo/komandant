package launcher

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/susoo/komandant/internal/model"
)

var runCmd = func(args ...string) (string, string, error) {
	cmd := exec.Command(args[0], args[1:]...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

// The komandant session is reserved for the remote-control controller claude.
// A repo whose `session` is also "komandant" would collide with it.
const (
	ControllerSession = "komandant"
	ControllerWindow  = "komandant"
	ControllerRCName  = "komandant"
	// ControllerAgentName is the project agent (.claude/agents/<name>.md) whose
	// body becomes the controller's system prompt, replacing the default.
	ControllerAgentName = "komandant-controller"
)

var loginShells = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "fish": true,
	"dash": true, "ksh": true, "tcsh": true, "csh": true,
}

// WindowName is the tmux window's display name: the issue's conventional-commit
// title with its number appended, e.g. "fix: blabla bla (43)".
func WindowName(issue model.Issue) string {
	return fmt.Sprintf("%s (%d)", issue.Title, issue.Number)
}

// WorktreeName is the git worktree/branch name passed to `claude -w`. It must be
// filesystem- and ref-safe, so it stays the plain "issue-N" form regardless of
// the (spaced, punctuated) window display name.
func WorktreeName(number int) string {
	return fmt.Sprintf("issue-%d", number)
}

// WorkerRCName is the worker's Remote Control channel, globally unique across
// repos so the controller can address a specific worker. Issue numbers repeat
// across repos, so it is prefixed with the repo's tmux session.
func WorkerRCName(repo model.RepoConfig, number int) string {
	return fmt.Sprintf("%s-issue-%d", repo.Session, number)
}

// ControllerAlive reports whether a claude is running in the controller window.
// It inspects the pane's current command: a login shell means claude has exited
// and left a bare prompt; anything else (node/claude) means it is up.
//
// A list-panes error means the session or window is absent, which is just the
// not-alive signal — a genuinely broken tmux surfaces loudly in SpawnController.
func ControllerAlive() bool {
	out, _, err := runCmd("tmux", "list-panes",
		"-t", ControllerSession+":"+ControllerWindow,
		"-F", "#{pane_current_command}")
	if err != nil {
		return false
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return false
	}
	return !loginShells[fields[0]]
}

// controllerInner builds the claude command for the controller window.
//   - --agent gives it the orchestrator persona (replaces the default prompt).
//   - --settings claudeMdExcludes drops only workdir's CLAUDE.md (the project
//     dev rules); the user-global ~/.claude/CLAUDE.md still loads.
//   - --append-system-prompt injects the managed-repos block when non-empty.
func controllerInner(workdir, appendPrompt string) string {
	excludes := fmt.Sprintf(`{"claudeMdExcludes":[%q]}`, filepath.Join(workdir, "CLAUDE.md"))
	inner := fmt.Sprintf("claude --remote-control %s --dangerously-skip-permissions --effort max --agent %s --settings %s",
		ControllerRCName, ControllerAgentName, shellQuote(excludes))
	if appendPrompt != "" {
		inner += " --append-system-prompt " + shellQuote(appendPrompt)
	}
	return inner
}

// sessionExists reports whether the named tmux session is present. A non-nil
// error means the session is absent (has-session exits non-zero) — a genuinely
// broken tmux surfaces loudly at the create call that follows.
func sessionExists(name string) bool {
	_, _, err := runCmd("tmux", "has-session", "-t", name)
	return err == nil
}

// ControllerSpawnCmd returns the tmux command that creates the controller,
// based on current tmux state, without destroying anything:
//   - session absent       → new-session (session + window)
//   - window absent         → new-window in the existing session
//   - window present (dead) → respawn-window, replacing the dead shell
//
// Probing is read-only, so this is also safe to call in dry-run.
func ControllerSpawnCmd(workdir, appendPrompt string) ([]string, error) {
	inner := controllerInner(workdir, appendPrompt)
	target := ControllerSession + ":" + ControllerWindow
	if !sessionExists(ControllerSession) {
		return []string{
			"tmux", "new-session", "-d",
			"-s", ControllerSession, "-n", ControllerWindow,
			"-c", workdir, inner,
		}, nil
	}
	win, err := HasWindow(ControllerSession, ControllerWindow)
	if err != nil {
		return nil, err
	}
	if win {
		return []string{
			"tmux", "respawn-window", "-k",
			"-t", target, "-c", workdir, inner,
		}, nil
	}
	return []string{
		"tmux", "new-window", "-d",
		"-t", ControllerSession, "-n", ControllerWindow,
		"-c", workdir, inner,
	}, nil
}

// SpawnController creates the controller window only where it is missing or
// dead, never tearing down an existing session or live window.
func SpawnController(workdir, appendPrompt string) error {
	cmd, err := ControllerSpawnCmd(workdir, appendPrompt)
	if err != nil {
		return err
	}
	_, stderr, err := runCmd(cmd...)
	if err != nil {
		return fmt.Errorf("controller %s failed for session %q: %s",
			cmd[1], ControllerSession, strings.TrimSpace(stderr))
	}
	return nil
}

// EnsureController spawns the controller if it is not already alive.
// It returns true when a spawn happened.
func EnsureController(workdir, appendPrompt string) (bool, error) {
	if ControllerAlive() {
		return false, nil
	}
	if err := SpawnController(workdir, appendPrompt); err != nil {
		return false, err
	}
	return true, nil
}

// HasWindow reports whether the session has a window named name. An absent
// session means no such window (false, nil) — BuildCommand then creates the
// session on launch; a genuine list-windows failure on an existing session
// still surfaces loudly.
func HasWindow(session, name string) (bool, error) {
	if !sessionExists(session) {
		return false, nil
	}
	out, stderr, err := runCmd("tmux", "list-windows", "-t", session, "-F", "#{window_name}")
	if err != nil {
		return false, fmt.Errorf("tmux list-windows failed for session %q: %s",
			session, strings.TrimSpace(stderr))
	}
	// Split on newlines, not whitespace: window names carry spaces (e.g.
	// "fix: blabla bla (43)"), so strings.Fields would shred them into tokens.
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == name {
			return true, nil
		}
	}
	return false, nil
}

// shellQuote wraps s in single quotes, escaping embedded single quotes,
// the Go analog of Python's shlex.quote.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// BuildCommand returns the tmux command that launches the issue worker.
// When the repo session is absent it is created with the issue window as its
// first window (new-session); otherwise the window is added (new-window).
// Probing is read-only, so this is safe in dry-run.
func BuildCommand(repo model.RepoConfig, issue model.Issue, promptFile string) []string {
	inner := fmt.Sprintf(`claude --remote-control %s -w %s --dangerously-skip-permissions "$(cat %s)"`,
		WorkerRCName(repo, issue.Number), WorktreeName(issue.Number), shellQuote(promptFile))
	if !sessionExists(repo.Session) {
		return []string{
			"tmux", "new-session", "-d",
			"-s", repo.Session,
			"-n", WindowName(issue),
			"-c", repo.Path,
			inner,
		}
	}
	return []string{
		"tmux", "new-window", "-d",
		"-t", repo.Session,
		"-n", WindowName(issue),
		"-c", repo.Path,
		inner,
	}
}

func Launch(repo model.RepoConfig, issue model.Issue, promptFile string) error {
	cmd := BuildCommand(repo, issue, promptFile)
	_, stderr, err := runCmd(cmd...)
	if err != nil {
		return fmt.Errorf("tmux %s failed for issue #%d (session %q): %s",
			cmd[1], issue.Number, repo.Session, strings.TrimSpace(stderr))
	}
	return nil
}
