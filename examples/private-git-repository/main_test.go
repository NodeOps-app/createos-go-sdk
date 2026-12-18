package main

import "testing"

func TestRepositoryURL(t *testing.T) {
	for _, input := range []string{"https://github.com/team/repo", "https://github.com/team/repo.git"} {
		actual, err := repositoryURL(input)
		if err != nil || actual != "https://github.com/team/repo.git" {
			t.Errorf("repositoryURL(%q) = %q, %v", input, actual, err)
		}
	}
	for _, input := range []string{
		"https://user:password@github.com/team/repo.git", "https://github.com.evil.test/team/repo",
		"http://github.com/team/repo", "https://github.com/team/repo?token=value",
		"https://github.com/team/repo#fragment", "https://github.com/team/..",
		"https://github.com/team/repo;echo", "https://github.com/team/repo\n",
	} {
		if _, err := repositoryURL(input); err == nil {
			t.Errorf("accepted unsafe URL %q", input)
		}
	}
}
