package prompt

import (
	"os"
	"strings"
	"testing"

	"github.com/susoo/komandant/internal/model"
)

func labels() map[string]string {
	return map[string]string{"in_progress": "ip", "finished": "fin", "feedback": "fb"}
}

func TestRenderContainsArgsAndHeader(t *testing.T) {
	out := Render(model.Issue{Number: 7}, "owner/repo", labels())
	wantArgs := `args: {"issue": 7, "slug": "owner/repo", "labels": {"in_progress": "ip", "finished": "fin", "feedback": "fb"}}`
	if !strings.Contains(out, wantArgs) {
		t.Fatalf("args line missing/wrong:\n%s", out)
	}
	if !strings.HasPrefix(out, "Run the /komandant-implement workflow.\n") {
		t.Fatalf("header wrong:\n%s", out)
	}
	if !strings.Contains(out, "This GitHub issue (#7, repo owner/repo)") {
		t.Fatalf("body reference wrong:\n%s", out)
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

func TestWritePromptFile(t *testing.T) {
	p, err := WritePromptFile(model.Issue{Number: 7}, "owner/repo", labels())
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
	if string(data) != Render(model.Issue{Number: 7}, "owner/repo", labels()) {
		t.Fatal("file content != Render output")
	}
}
