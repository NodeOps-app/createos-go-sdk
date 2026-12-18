package main

import (
	"encoding/json"
	"testing"

	"github.com/NodeOps-app/createos-go-sdk/structs"
)

func TestRepositoryURL(t *testing.T) {
	for _, input := range []string{"https://github.com/team/repo", "https://github.com/team/repo.git"} {
		actual, err := repositoryURL(input)
		if err != nil || actual != "https://github.com/team/repo.git" {
			t.Errorf("repositoryURL(%q) = %q, %v", input, actual, err)
		}
	}
	for _, input := range []string{
		"https://github.com/team/..git", "https://github.com/team/...git", "https://github.com/team/.git",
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

func TestDotPrefixedRepository(t *testing.T) {
	actual, err := repositoryURL("https://github.com/team/.github-private")
	if err != nil || actual != "https://github.com/team/.github-private.git" {
		t.Fatalf("dot-prefixed URL rejected: %v", err)
	}
}

func TestRequiresHTTPS(t *testing.T) {
	if err := requireHTTPS("https://api.sb.createos.sh"); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"http://api.example.test", "http://localhost:8080"} {
		if err := requireHTTPS(value); err == nil {
			t.Fatalf("accepted insecure API endpoint %q", value)
		}
	}
}

func TestCommandResultErrors(t *testing.T) {
	for _, wire := range []string{`{"error":"failed to start command"}`, `{"exit_code":0,"error":"failed to start command"}`, `{"exit_code":1}`} {
		var result structs.CommandResult
		if err := json.Unmarshal([]byte(wire), &result); err != nil {
			t.Fatal(err)
		}
		if commandSucceeded(result) {
			t.Fatalf("accepted failed command %s", wire)
		}
	}
	if !commandSucceeded(structs.CommandResult{ExitCode: 0}) {
		t.Fatal("rejected successful command")
	}
}
