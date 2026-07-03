package prompt

import (
	"os"
	"strings"
	"testing"

	"github.com/susoo/komandant/internal/model"
)

func labels() map[string]string {
	return map[string]string{"in_progress": "ip", "in_review": "ir", "feedback": "fb"}
}

func TestRenderContainsArgsAndHeader(t *testing.T) {
	out := Render(model.Issue{Number: 7}, "owner/repo", labels(), false)
	wantArgs := `args: {"issue": 7, "slug": "owner/repo", "labels": {"in_progress": "ip", "in_review": "ir", "feedback": "fb"}, "audit_docs": false}`
	if !strings.Contains(out, wantArgs) {
		t.Fatalf("args line missing/wrong:\n%s", out)
	}
	if !strings.HasPrefix(out, "Run the /komandant-implement workflow.\n") {
		t.Fatalf("header wrong:\n%s", out)
	}
	if !strings.Contains(out, "Issue #7 of repo owner/repo") {
		t.Fatalf("body reference wrong:\n%s", out)
	}
	if strings.Contains(out, "finished") {
		t.Fatalf("finished label leaked into prompt:\n%s", out)
	}
}

func TestRenderAuditDocsTrue(t *testing.T) {
	out := Render(model.Issue{Number: 7}, "owner/repo", labels(), true)
	if !strings.Contains(out, `"audit_docs": true`) {
		t.Fatalf("audit_docs not rendered:\n%s", out)
	}
}

func TestControllerContext(t *testing.T) {
	if got := ControllerContext(nil, nil); got != "" {
		t.Fatalf("empty repos: want \"\", got %q", got)
	}
	repos := []model.RepoConfig{
		{Path: "/a", Session: "coach"},
		{Path: "/b", Session: "er"},
	}
	slugs := map[string]string{"/a": "o/coach", "/b": "o/er"}
	want := "Managed repos (komandant config):\n" +
		"- o/coach — session \"coach\" — /a\n" +
		"- o/er — session \"er\" — /b"
	if got := ControllerContext(repos, slugs); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func babysitParams() BabysitParams {
	return BabysitParams{
		Issue: 7, Slug: "owner/repo", Branch: "fix/thing-7",
		PR: 12, PRURL: "https://github.com/owner/repo/pull/12",
		Round: 2, MaxRounds: 3, Reasons: "failing checks, merge conflicts",
	}
}

func TestRenderBabysitExact(t *testing.T) {
	want := "You are the komandant babysitter for PR #12 (https://github.com/owner/repo/pull/12) on branch fix/thing-7 of owner/repo (issue #7), round 2/3.\n" +
		"\n" +
		"The PR needs attention: failing checks, merge conflicts.\n" +
		"\n" +
		"You are in the PR's worktree. Do whichever of these apply:\n" +
		"- Failing CI: inspect with `gh pr checks` and `gh run view --log-failed`, reproduce locally, fix, and run the repo's tests.\n" +
		"- CHANGES_REQUESTED / review comments: read them with `gh pr view --comments` and `gh api repos/owner/repo/pulls/12/comments`, implement the requested changes, and reply to each thread.\n" +
		"- Merge conflicts: rebase onto the base branch (or merge it in), resolve, and run the tests afterwards.\n" +
		"\n" +
		"When done, commit and push to the same branch.\n" +
		"\n" +
		"Rules:\n" +
		"- NEVER merge or close the PR.\n" +
		"- Never touch issue labels — the daemon owns label transitions.\n" +
		"- Never weaken or delete tests or checks to make things green.\n" +
		"- If you are genuinely blocked on a human decision, comment on the PR explaining why, then stop.\n"
	if got := RenderBabysit(babysitParams()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestWriteBabysitPromptFile(t *testing.T) {
	p, err := WriteBabysitPromptFile(babysitParams())
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(p)
	if !strings.Contains(p, "komandant-babysit-7-") {
		t.Fatalf("temp name = %q", p)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != RenderBabysit(babysitParams()) {
		t.Fatal("file content != RenderBabysit output")
	}
}

func TestWritePromptFile(t *testing.T) {
	p, err := WritePromptFile(model.Issue{Number: 7}, "owner/repo", labels(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(p)
	if !strings.Contains(p, "komandant-issue-7-") {
		t.Fatalf("temp name = %q", p)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != Render(model.Issue{Number: 7}, "owner/repo", labels(), false) {
		t.Fatal("file content != Render output")
	}
}
