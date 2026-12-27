package github

import "testing"

func TestParseAddress(t *testing.T) {
	for in, want := range map[string]Address{
		"https://github.com/acme/app":                     {"github.com", "acme", "app", 0},
		"https://github.com/acme/app/":                    {"github.com", "acme", "app", 0},
		"https://github.com/acme/app.git":                 {"github.com", "acme", "app", 0},
		"https://github.com/acme/app/pulls":               {"github.com", "acme", "app", 0},
		"https://github.com/acme/app/pulls?q=is%3Aopen":   {"github.com", "acme", "app", 0},
		"https://GitHub.com/Acme/.my_app-2.x":             {"github.com", "Acme", ".my_app-2.x", 0},
		"https://github.com/acme/app/pull/7":              {"github.com", "acme", "app", 7},
		"https://github.com/acme/app/pull/7/files":        {"github.com", "acme", "app", 7},
		"https://github.com/acme/app/pull/7/files?w=1#r1": {"github.com", "acme", "app", 7},
		"https://github.com/acme/app/pull/7#issue-1":      {"github.com", "acme", "app", 7},
		"https://git.example.com:8443/a/b":                {"git.example.com:8443", "a", "b", 0},
	} {
		if a, err := ParseAddress(in); err != nil || a != want {
			t.Errorf("%s: %+v %v", in, a, err)
		}
	}
	for _, in := range []string{
		"", "acme/app", "github.com/acme/app", "http://github.com/acme/app", "ssh://git@github.com/acme/app", "git@github.com:acme/app",
		"https://me@github.com/acme/app", "https://me:secret@github.com/acme/app", "https:///acme/app", "https://-x/acme/app",
		"https://github.com", "https://github.com/acme", "https://github.com/acme/..", "https://github.com/./app", "https://github.com/acme/.git",
		"https://github.com/-acme/app", "https://github.com/acme/-app", "https://github.com/acme/a%20b", "https://github.com/acme/a%2Fb/x", "https://github.com/acme/a'b",
		"https://github.com/acme/app/issues/7", "https://github.com/acme/app/pull", "https://github.com/acme/app/pull/x", "https://github.com/acme/app/pull/0",
		"https://github.com/acme/app/pull/-7", "https://github.com/acme/app/pull/99999999999999999999", "https://github.com/acme/app/tree/main",
	} {
		if a, err := ParseAddress(in); err == nil || a != (Address{}) {
			t.Errorf("%q is accepted: %+v", in, a)
		}
	}
	a := Address{"github.com", "acme", "app", 7}
	if a.Project() != "github.com/acme/app" || a.URL() != "https://github.com/acme/app" {
		t.Error(a.Project(), a.URL())
	}
}

func TestProject(t *testing.T) {
	h, c := client(t)
	t.Setenv("GH_REPO", "github.com/some/other")
	for _, want := range []string{"github.com/acme/app", "git.example.com/a/b"} {
		c.Project = want
		if _, _, err := c.List(t.Context()); err != nil || h.Project() != want {
			t.Errorf("gh was asked about %q: %v", h.Project(), err)
		}
	}
	c.Project = ""
	if c.List(t.Context()); h.Project() != "github.com/some/other" {
		t.Errorf("the user's own choice became %q", h.Project())
	}
}
