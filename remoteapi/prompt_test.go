package remoteapi

import "testing"

func TestPrompt(t *testing.T) {
	const afterReview = "After that, commit all the changes, fixes included, to the repository with a relevant commit message."
	cases := []struct {
		name string
		task string
		e    Extras
		want string
	}{
		{"plain", "  fix it ", Extras{}, "fix it"},
		{"review", "fix it", Extras{Review: true}, "fix it\n\n" + ReviewText},
		{"commit", "fix it", Extras{Commit: true}, "fix it\n\n" + CommitText},
		{"review and commit", "fix it", Extras{Review: true, Commit: true}, "fix it\n\n" + ReviewText + "\n" + afterReview},
		{"empty task", "   ", Extras{Review: true, Commit: true}, ""},
		{"subagents and commit", "fix it", Extras{Subagents: true, Commit: true}, "fix it\n\n" + SubagentsText + "\n" + CommitText},
		{"context", "fix it", Extras{Context: "  use the v2 API \n", Commit: true}, "fix it\n\nAdditional context:\nuse the v2 API\n\n" + CommitText},
		{"blank context", "fix it", Extras{Context: "  "}, "fix it"},
		{"context without task", "", Extras{Context: "ctx"}, ""},
		{"all", "fix it", Extras{Subagents: true, Review: true, Commit: true, Context: " ctx "},
			"fix it\n\nAdditional context:\nctx\n\n" + SubagentsText + "\n" + ReviewText + "\n" + afterReview},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Prompt(c.task, c.e); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestTasksText(t *testing.T) {
	cases := []struct {
		name  string
		tasks []string
		want  string
	}{
		{"single trimmed, blanks dropped", []string{" one ", ""}, "one"},
		{"none", nil, ""},
		{"all blank", []string{" ", ""}, ""},
		{"single", []string{"one"}, "one"},
		{"two", []string{"one", "two\nlines"}, "Do each of the following 2 tasks.\n\nTask 1:\none\n\nTask 2:\ntwo\nlines"},
		{"blanks skipped in numbering", []string{"a", " ", "b", "c"}, "Do each of the following 3 tasks.\n\nTask 1:\na\n\nTask 2:\nb\n\nTask 3:\nc"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := TasksText(c.tasks); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestWithExtraContext(t *testing.T) {
	cases := []struct {
		name, prompt, extra, want string
	}{
		{"no extra", "do it", "", "do it"},
		{"blank extra", "do it", " ", "do it"},
		{"blank prompt", " ", "x", " "},
		{"appended", "do it\n", " never npm \n", "do it\n\nExtra context:\nnever npm"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := WithExtraContext(c.prompt, c.extra); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
