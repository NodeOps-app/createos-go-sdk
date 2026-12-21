// Command archive-source initializes a sandbox from an HTTPS TAR or ZIP archive.
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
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
	strip := 1
	if value, ok := os.LookupEnv("ARCHIVE_STRIP_COMPONENTS"); ok {
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("invalid strip count")
		}
		strip = parsed
	}
	client, err := sandbox.NewClient()
	if err != nil {
		return err
	}
	box, err := client.CreateSandbox(context.Background(), structs.CreateSandboxRequest{Shape: "s-1vcpu-1gb", RootFS: "devbox:1", TimeoutMinutes: 10, Source: &structs.ArchiveSource{URL: os.Getenv("ARCHIVE_URL"), StripComponents: strip}})
	if err != nil {
		return err
	}
	fmt.Println("created:", box.ID())
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := box.Destroy(ctx); err != nil {
			result = err
		} else {
			fmt.Println("destroyed:", box.ID())
		}
	}()
	response, err := box.RunCommand(context.Background(), structs.RunCommandRequest{Command: "pwd"}, structs.ExecOptions{})
	if err != nil {
		return err
	}
	if response.Result.ExitCode != 0 || response.Result.ErrorMessage != "" || strings.TrimSpace(response.Result.StandardOutput) != "/workspace/repo" {
		return fmt.Errorf("archive inspection failed")
	}
	override, err := box.RunCommand(context.Background(), structs.RunCommandRequest{Command: "pwd"}, structs.ExecOptions{WorkingDirectory: "/tmp"})
	if err != nil {
		return err
	}
	if override.Result.ExitCode != 0 || override.Result.ErrorMessage != "" || strings.TrimSpace(override.Result.StandardOutput) != "/tmp" {
		return fmt.Errorf("archive directory override failed")
	}
	fmt.Println("Archive ready in /workspace/repo")
	return nil
}
