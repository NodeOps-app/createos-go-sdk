// Command archive-source initializes a sandbox from an HTTPS TAR or ZIP archive.
package main

import (
	"context"
	"fmt"
	"os"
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
	client, err := sandbox.NewClient()
	if err != nil {
		return err
	}
	box, err := client.CreateSandbox(context.Background(), structs.CreateSandboxRequest{Shape: "s-1vcpu-1gb", RootFS: "devbox:1", TimeoutMinutes: 10, Source: &structs.ArchiveSource{URL: os.Getenv("ARCHIVE_URL")}})
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := box.Destroy(ctx); err != nil {
			result = err
		}
	}()
	response, err := box.RunCommand(context.Background(), structs.RunCommandRequest{Command: "pwd"}, structs.ExecOptions{})
	if err != nil {
		return err
	}
	if response.Result.ExitCode != 0 || response.Result.ErrorMessage != "" {
		return fmt.Errorf("archive inspection failed")
	}
	fmt.Println("Archive ready in /workspace/repo")
	return nil
}
