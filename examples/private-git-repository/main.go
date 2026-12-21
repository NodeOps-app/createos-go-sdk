// Command private-git-repository creates a sandbox from a private Git source.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/NodeOps-app/createos-go-sdk/sandbox"
	"github.com/NodeOps-app/createos-go-sdk/structs"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() (result error) {
	var revision *string
	if value, ok := os.LookupEnv("GIT_REVISION"); ok {
		revision = &value
	}
	client, err := sandbox.NewClient()
	if err != nil {
		return err
	}
	instance, err := client.CreateSandbox(context.Background(), structs.CreateSandboxRequest{
		Shape: "s-1vcpu-1gb", RootFS: "devbox:1", TimeoutMinutes: 10,
		Source: &structs.GitSource{
			Type: "git", URL: os.Getenv("GIT_REPO_URL"), Username: "x-access-token", Password: os.Getenv("GIT_ACCESS_TOKEN"), Depth: 1, Revision: revision,
		},
	})
	if err != nil {
		return err
	}
	fmt.Println("created:", instance.ID())
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := instance.Destroy(ctx); err != nil {
			result = errors.New("sandbox cleanup failed")
		}
	}()
	location, err := instance.RunCommand(context.Background(), structs.RunCommandRequest{Command: "pwd"}, structs.ExecOptions{WorkingDirectory: "/tmp"})
	if err != nil || location.Result.ExitCode != 0 || location.Result.ErrorMessage != "" || strings.TrimSpace(location.Result.StandardOutput) != "/tmp" {
		return errors.New("working directory override failed")
	}
	inspected, err := instance.RunCommand(context.Background(), structs.RunCommandRequest{Command: "git", Arguments: []string{"status", "--short"}}, structs.ExecOptions{})
	if err != nil || inspected.Result.ExitCode != 0 || inspected.Result.ErrorMessage != "" {
		return errors.New("repository inspection failed")
	}
	fmt.Println("Private repository cloned into /workspace/repo")
	// Run your build or analysis commands here without passing the Git token.
	return nil
}
