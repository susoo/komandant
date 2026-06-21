package launcher

import (
	"bytes"
	"fmt"
	"os/exec"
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

func WindowName(number int) string {
	return fmt.Sprintf("issue-%d", number)
}

func HasWindow(session, name string) (bool, error) {
	out, stderr, err := runCmd("tmux", "list-windows", "-t", session, "-F", "#{window_name}")
	if err != nil {
		return false, fmt.Errorf("tmux list-windows failed for session %q: %s",
			session, strings.TrimSpace(stderr))
	}
	for _, w := range strings.Fields(out) {
		if w == name {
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

func BuildCommand(repo model.RepoConfig, issue model.Issue, promptFile string) []string {
	name := WindowName(issue.Number)
	inner := fmt.Sprintf(`claude -w %s --dangerously-skip-permissions "$(cat %s)"`,
		name, shellQuote(promptFile))
	return []string{
		"tmux", "new-window", "-d",
		"-t", repo.Session,
		"-n", name,
		"-c", repo.Path,
		inner,
	}
}

func Launch(repo model.RepoConfig, issue model.Issue, promptFile string) error {
	cmd := BuildCommand(repo, issue, promptFile)
	_, stderr, err := runCmd(cmd...)
	if err != nil {
		return fmt.Errorf("tmux new-window failed for issue #%d (session %q): %s",
			issue.Number, repo.Session, strings.TrimSpace(stderr))
	}
	return nil
}
