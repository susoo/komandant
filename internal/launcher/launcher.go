package launcher

import (
	"bytes"
	"fmt"
	"log/slog"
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

// The komandant session is reserved for the remote-control controller claude;
// config validation rejects repos that claim it.
const (
	ControllerSession = "komandant"
	ControllerWindow  = "komandant"
	ControllerRCName  = "komandant"
	// ControllerAgentName is the plugin-scoped agent whose body becomes the
	// controller's system prompt, replacing the default. It resolves from the
	// user-scope-installed komandant plugin, independent of the daemon's cwd.
	ControllerAgentName = "komandant:komandant-controller"
)

var loginShells = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "fish": true,
	"dash": true, "ksh": true, "tcsh": true, "csh": true,
}

// BranchName is the git worktree/branch name passed to `claude -w` and, matching
// wtn's convention, the tmux window name too (one identifier for both). It is
// derived from the issue's conventional-commit title "<type>: <desc>" ->
// "<type>/<slug>-<number>", e.g. "fix: blabla bla" (issue 43) -> "fix/blabla-bla-43".
// A "(scope)" or "!" on the type is dropped.
//
// The trailing issue number keeps every branch unique even when two titles
// slugify identically, so the second issue is never silently skipped as an
// existing window and the hasWindow check stays a per-issue idempotency guard.
//
// A title not in conventional-commit form is an error: komandant fails loud
// rather than guess a branch.
func BranchName(issue model.Issue) (string, error) {
	typPart, desc, ok := strings.Cut(issue.Title, ":")
	if !ok {
		return "", fmt.Errorf("issue #%d title %q is not conventional-commit form (no %q prefix)", issue.Number, issue.Title, "type:")
	}
	typ, slug := slugify(commitType(typPart)), slugify(desc)
	if typ == "" || slug == "" {
		return "", fmt.Errorf("issue #%d title %q yields empty branch (type=%q slug=%q)", issue.Number, issue.Title, typ, slug)
	}
	// claude's `-w` rejects worktree names longer than maxBranchLen; cap the slug
	// so the branch fits, keeping the "<type>/" prefix and "-<number>" suffix.
	suffix := fmt.Sprintf("-%d", issue.Number)
	budget := maxBranchLen - len(typ) - len("/") - len(suffix)
	if budget < 1 {
		return "", fmt.Errorf("issue #%d: type %q and number leave no room for a branch slug within %d chars", issue.Number, typ, maxBranchLen)
	}
	if len(slug) > budget {
		slug = strings.TrimRight(slug[:budget], "-")
	}
	return fmt.Sprintf("%s/%s%s", typ, slug, suffix), nil
}

// maxBranchLen is claude's `-w` worktree-name limit ("must be 64 characters or
// fewer"); a longer name makes the worker exit at startup before creating the
// worktree, so BranchName caps to it.
const maxBranchLen = 64

// commitType strips a conventional-commit "(scope)" and "!" from the pre-colon
// part: "feat(api)!" -> "feat".
func commitType(s string) string {
	if i := strings.IndexAny(s, "(!"); i >= 0 {
		s = s[:i]
	}
	return s
}

// slugify lowercases s and collapses each run of non-alphanumeric characters to a
// single hyphen, dropping leading/trailing ones: "Add OAuth login!" -> "add-oauth-login".
func slugify(s string) string {
	var b strings.Builder
	sep := false // a separator is pending before the next alphanumeric
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if sep && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			sep = false
			continue
		}
		sep = true
	}
	return b.String()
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
		"-t", "="+ControllerSession+":"+ControllerWindow,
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

// effortModelFlags renders optional " --effort X --model Y" for a claude argv.
// An empty value omits its flag so claude's own default applies.
func effortModelFlags(effort, modelName string) string {
	var s string
	if effort != "" {
		s += " --effort " + effort
	}
	if modelName != "" {
		s += " --model " + modelName
	}
	return s
}

// controllerInner builds the claude command for the controller window.
//   - --agent gives it the orchestrator persona (replaces the default prompt).
//   - --settings claudeMdExcludes drops only workdir's CLAUDE.md (the project
//     dev rules); the user-global ~/.claude/CLAUDE.md still loads.
//   - --append-system-prompt injects the managed-repos block when non-empty.
func controllerInner(workdir, appendPrompt, effort, modelName string) string {
	excludes := fmt.Sprintf(`{"claudeMdExcludes":[%q]}`, filepath.Join(workdir, "CLAUDE.md"))
	inner := fmt.Sprintf("claude --remote-control %s --dangerously-skip-permissions%s --agent %s --settings %s",
		ControllerRCName, effortModelFlags(effort, modelName), ControllerAgentName, shellQuote(excludes))
	if appendPrompt != "" {
		inner += " --append-system-prompt " + shellQuote(appendPrompt)
	}
	return inner
}

// sessionExists reports whether the named tmux session is present. A non-nil
// error means the session is absent (has-session exits non-zero) — a genuinely
// broken tmux surfaces loudly at the create call that follows.
//
// Session -t targets use tmux's "=name" exact-match form here and everywhere
// else — a bare name prefix-matches (-t app matches app2).
func sessionExists(name string) bool {
	_, _, err := runCmd("tmux", "has-session", "-t", "="+name)
	return err == nil
}

// ControllerSpawnCmd returns the tmux command that creates the controller,
// based on current tmux state, without destroying anything:
//   - session absent       → new-session (session + window)
//   - window absent         → new-window in the existing session
//   - window present (dead) → respawn-window, replacing the dead shell
//
// Probing is read-only, so this is also safe to call in dry-run.
func ControllerSpawnCmd(workdir, appendPrompt, effort, modelName string) ([]string, error) {
	inner := controllerInner(workdir, appendPrompt, effort, modelName)
	target := "=" + ControllerSession + ":" + ControllerWindow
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
		"-t", "=" + ControllerSession, "-n", ControllerWindow,
		"-c", workdir, inner,
	}, nil
}

// SpawnController creates the controller window only where it is missing or
// dead, never tearing down an existing session or live window.
func SpawnController(workdir, appendPrompt, effort, modelName string) error {
	cmd, err := ControllerSpawnCmd(workdir, appendPrompt, effort, modelName)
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
func EnsureController(workdir, appendPrompt, effort, modelName string) (bool, error) {
	if ControllerAlive() {
		return false, nil
	}
	if err := SpawnController(workdir, appendPrompt, effort, modelName); err != nil {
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
	out, stderr, err := runCmd("tmux", "list-windows", "-t", "="+session, "-F", "#{window_name}")
	if err != nil {
		return false, fmt.Errorf("tmux list-windows failed for session %q: %s",
			session, strings.TrimSpace(stderr))
	}
	// tmux prints one window name per line; compare whole lines.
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

// workerInner builds the claude invocation shared by worker and babysitter
// windows. The prompt file deletes itself once read, so a successful launch
// leaves no temp file behind.
func workerInner(repo model.RepoConfig, number int, branch, promptFile, effort, modelName string) string {
	q := shellQuote(promptFile)
	return fmt.Sprintf(`claude --remote-control %s -w %s --dangerously-skip-permissions%s "$(cat %s; rm -f %s)"`,
		WorkerRCName(repo, number), branch, effortModelFlags(effort, modelName), q, q)
}

// BuildCommand returns the tmux command that launches the issue worker.
// When the repo session is absent it is created with the issue window as its
// first window (new-session); otherwise the window is added (new-window).
// Probing is read-only, so this is safe in dry-run.
func BuildCommand(repo model.RepoConfig, issue model.Issue, branch, promptFile, effort, modelName string) []string {
	inner := workerInner(repo, issue.Number, branch, promptFile, effort, modelName)
	if !sessionExists(repo.Session) {
		return []string{
			"tmux", "new-session", "-d",
			"-s", repo.Session,
			"-n", branch,
			"-c", repo.Path,
			inner,
		}
	}
	return []string{
		"tmux", "new-window", "-d",
		"-t", "=" + repo.Session,
		"-n", branch,
		"-c", repo.Path,
		inner,
	}
}

func Launch(repo model.RepoConfig, issue model.Issue, branch, promptFile, effort, modelName string) error {
	cmd := BuildCommand(repo, issue, branch, promptFile, effort, modelName)
	_, stderr, err := runCmd(cmd...)
	if err != nil {
		return fmt.Errorf("tmux %s failed for issue #%d (session %q): %s",
			cmd[1], issue.Number, repo.Session, strings.TrimSpace(stderr))
	}
	return nil
}

// findWindowID returns the tmux window_id of the session window whose name is
// exactly name, or "" when the session or window is absent. Targeting by id,
// never by name: tmux `-t name` targets prefix-match, so a fuzzy hit could
// kill an unrelated window.
func findWindowID(session, name string) (string, error) {
	if !sessionExists(session) {
		return "", nil
	}
	out, stderr, err := runCmd("tmux", "list-windows", "-t", "="+session, "-F", "#{window_id} #{window_name}")
	if err != nil {
		return "", fmt.Errorf("tmux list-windows failed for session %q: %s",
			session, strings.TrimSpace(stderr))
	}
	for _, line := range strings.Split(out, "\n") {
		id, winName, ok := strings.Cut(strings.TrimSpace(line), " ")
		if ok && winName == name {
			return id, nil
		}
	}
	return "", nil
}

// BabysitCommand returns the tmux command that launches a babysitter claude in
// the issue's window. An existing window (the idle worker) is respawned in
// place — killing the worker is intended, babysitters never reuse it via RC.
// Absent window → new-window; absent session → new-session, like the worker
// path. Probing is read-only, so this is safe in dry-run.
func BabysitCommand(repo model.RepoConfig, issueNumber int, branch, promptFile, effort, modelName string) ([]string, error) {
	inner := workerInner(repo, issueNumber, branch, promptFile, effort, modelName)
	if !sessionExists(repo.Session) {
		return []string{
			"tmux", "new-session", "-d",
			"-s", repo.Session,
			"-n", branch,
			"-c", repo.Path,
			inner,
		}, nil
	}
	id, err := findWindowID(repo.Session, branch)
	if err != nil {
		return nil, err
	}
	if id != "" {
		return []string{
			"tmux", "respawn-window", "-k",
			"-t", "=" + repo.Session + ":" + id,
			"-c", repo.Path,
			inner,
		}, nil
	}
	return []string{
		"tmux", "new-window", "-d",
		"-t", "=" + repo.Session,
		"-n", branch,
		"-c", repo.Path,
		inner,
	}, nil
}

func LaunchBabysit(repo model.RepoConfig, issueNumber int, branch, promptFile, effort, modelName string) error {
	cmd, err := BabysitCommand(repo, issueNumber, branch, promptFile, effort, modelName)
	if err != nil {
		return err
	}
	_, stderr, err := runCmd(cmd...)
	if err != nil {
		return fmt.Errorf("tmux %s failed for issue #%d (session %q): %s",
			cmd[1], issueNumber, repo.Session, strings.TrimSpace(stderr))
	}
	return nil
}

// Reap tears down a merged branch's leftovers: the tmux window, the git
// worktree (no --force — a dirty worktree is warned about and left for a
// human), and the local branch (safe -d only). Best-effort by design: every
// failure is logged and never aborts the poll cycle.
func Reap(repo model.RepoConfig, branch string, log *slog.Logger) {
	id, err := findWindowID(repo.Session, branch)
	switch {
	case err != nil:
		log.Warn("reap: window lookup failed", "session", repo.Session, "window", branch, "err", err)
	case id != "":
		if _, stderr, err := runCmd("tmux", "kill-window", "-t", "="+repo.Session+":"+id); err != nil {
			log.Warn("reap: kill-window failed", "session", repo.Session, "window", branch,
				"stderr", strings.TrimSpace(stderr))
		}
	}
	out, stderr, err := runCmd("git", "-C", repo.Path, "worktree", "list", "--porcelain")
	if err != nil {
		log.Warn("reap: worktree list failed", "repo", repo.Path, "stderr", strings.TrimSpace(stderr))
		return
	}
	if path := worktreeFor(out, branch); path != "" {
		if _, stderr, err := runCmd("git", "-C", repo.Path, "worktree", "remove", path); err != nil {
			log.Warn("reap: worktree remove failed, leaving it in place", "worktree", path,
				"stderr", strings.TrimSpace(stderr))
			// branch -d cannot succeed while the worktree still holds the branch.
			return
		}
	}
	if _, stderr, err := runCmd("git", "-C", repo.Path, "branch", "-d", branch); err != nil {
		log.Warn("reap: branch delete failed", "branch", branch, "stderr", strings.TrimSpace(stderr))
	}
}

// worktreeFor extracts from `git worktree list --porcelain` output the path of
// the worktree checked out on branch, or "" when none is.
func worktreeFor(porcelain, branch string) string {
	var path string
	for _, line := range strings.Split(porcelain, "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			path = p
		} else if b, ok := strings.CutPrefix(line, "branch "); ok && b == "refs/heads/"+branch {
			return path
		}
	}
	return ""
}
