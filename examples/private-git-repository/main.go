// Command private-git-repository clones a private GitHub repository in a sandbox.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/NodeOps-app/createos-go-sdk/sandbox"
	"github.com/NodeOps-app/createos-go-sdk/structs"
)

const cloneScript = `set -eu
umask 077
IFS= read -r GIT_ACCESS_TOKEN
export GIT_ACCESS_TOKEN
helper=$(mktemp)
trap 'rm -f "$helper"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
cat > "$helper" <<'ASKPASS'
#!/bin/sh
case "$1" in
  *Username*) printf '%s\n' 'x-access-token' ;;
  *Password*) printf '%s\n' "$GIT_ACCESS_TOKEN" ;;
  *) exit 1 ;;
esac
ASKPASS
chmod 700 "$helper"
export GIT_ASKPASS="$helper" GIT_TERMINAL_PROMPT=0
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null LC_ALL=C
mkdir -p "$(dirname "$2")"
git -c credential.helper= -c http.followRedirects=false clone --depth=1 -- "$1" "$2"
unset GIT_ACCESS_TOKEN
`

func main() {
	if err := run(); err != nil {
		// Do not print API error bodies or raw output from credentialed commands.
		fmt.Fprintln(os.Stderr, "Private clone failed; check credentials, repository access, and sandbox connectivity")
		os.Exit(1)
	}
}

func run() (result error) {
	repo, err := repositoryURL(os.Getenv("GIT_REPO_URL"))
	if err != nil {
		return err
	}
	token := os.Getenv("GIT_ACCESS_TOKEN")
	if token == "" || strings.ContainsAny(token, "\r\n") {
		return errors.New("GIT_ACCESS_TOKEN must be a single-line token")
	}
	ctx := context.Background()
	client, err := sandbox.NewClient()
	if err != nil {
		return err
	}
	if err := requireHTTPS(client.BaseURL()); err != nil {
		return err
	}
	instance, err := client.CreateSandbox(ctx, structs.CreateSandboxRequest{
		Shape: "s-1vcpu-1gb", RootFS: "devbox:1", TimeoutMinutes: 10,
		Labels: map[string]string{"example": "private-git-repository"},
	})
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := instance.Destroy(cleanup); err != nil {
			result = errors.New("sandbox cleanup failed")
		}
	}()
	options := structs.ExecOptions{RequestOptions: structs.RequestOptions{Timeout: 180 * time.Second, DisableRetry: true}}
	setup, err := instance.RunCommand(ctx, structs.RunCommandRequest{Command: "sh", Arguments: []string{"-c", "command -v git >/dev/null || (apt-get update -qq && apt-get install -y --no-install-recommends git ca-certificates -qq)"}}, options)
	if err != nil || !commandSucceeded(setup.Result) {
		return errors.New("git prerequisite setup failed")
	}
	cloned, err := instance.RunCommand(ctx, structs.RunCommandRequest{
		Command: "sh", Arguments: []string{"-c", cloneScript, "private-git-clone", repo, "/workspace/repo"}, StandardInput: token + "\n",
	}, options)
	if err != nil || !commandSucceeded(cloned.Result) {
		return errors.New("private clone failed")
	}
	fmt.Println("Private repository cloned into /workspace/repo")
	// Run build or analysis commands here without passing the token.
	return nil
}

func repositoryURL(value string) (string, error) {
	if !regexp.MustCompile(`^https://github[.]com/[A-Za-z0-9_-][A-Za-z0-9_.-]*/[A-Za-z0-9_.-]+$`).MatchString(value) || strings.ContainsAny(value, "\r\n") {
		return "", errors.New("GIT_REPO_URL must be a credential-free GitHub HTTPS repository URL")
	}
	name := strings.TrimSuffix(value[strings.LastIndex(value, "/")+1:], ".git")
	if name == "" || name == "." || name == ".." {
		return "", errors.New("invalid repository name")
	}
	if !strings.HasSuffix(value, ".git") {
		value += ".git"
	}
	return value, nil
}

func requireHTTPS(value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" {
		return errors.New("this credentialed example requires an HTTPS CreateOS API URL")
	}
	return nil
}

func commandSucceeded(result structs.CommandResult) bool {
	return result.ExitCode == 0 && result.ErrorMessage == ""
}
