package sandbox

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/NodeOps-app/createos-go-sdk/structs"
)

func TestWorkingDirectoryCommandsAndProcesses(t *testing.T) {
	var bodies []map[string]any
	client, err := NewClient(WithAPIKey("offline"), WithoutRetry(), WithHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(req.Body)
		body := map[string]any{}
		_ = json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		if req.URL.Query().Get("stream") == "true" {
			r := jsonResponse(req, `{"exit_code":0}`+"\n")
			r.Header.Set("Content-Type", "application/x-ndjson")
			return r, nil
		}
		return jsonResponse(req, `{"status":"success","data":{"result":{"exit_code":0},"id":"sb-directory","status":"running"}}`), nil
	})}))
	if err != nil {
		t.Fatal(err)
	}
	plain := newInstance(client.transport, structs.SandboxResponse{ID: "sb-directory"})
	box := newInstance(client.transport, plain.Data(), "/workspace/repo")
	request := structs.RunCommandRequest{Command: "printf", Arguments: []string{"%s", "literal ; $(value)"}, StandardInput: "input"}
	if _, err := box.RunCommand(t.Context(), request, structs.ExecOptions{}); err != nil {
		t.Fatal(err)
	}
	last := func() map[string]any { return bodies[len(bodies)-1] }
	if last()["cmd"] != "sh" || last()["cwd"] != nil || last()["stdin"] != "input" {
		t.Fatalf("incorrect body: %v", last())
	}
	if !reflect.DeepEqual(last()["args"].([]any)[3:], []any{"/workspace/repo", "printf", "%s", "literal ; $(value)"}) {
		t.Fatal(last())
	}
	if request.Command != "printf" || len(request.Arguments) != 2 {
		t.Fatal("request mutated")
	}
	stream, err := box.StreamCommand(t.Context(), request, structs.ExecOptions{WorkingDirectory: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.Close()
	if last()["args"].([]any)[3] != "/tmp" {
		t.Fatal(last())
	}
	_, err = box.Processes().Create(t.Context(), structs.ManagedProcessCreateRequest{Command: "pwd"})
	if err != nil {
		t.Fatal(err)
	}
	if last()["cwd"] != "/workspace/repo" {
		t.Fatal(last())
	}
	_, err = box.Processes().Create(t.Context(), structs.ManagedProcessCreateRequest{Command: "pwd", WorkingDirectory: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	if last()["cwd"] != "/tmp" {
		t.Fatal(last())
	}
	delegated, err := box.WithAccessToken("offline-delegated")
	if err != nil || delegated.WorkingDirectory() != box.WorkingDirectory() {
		t.Fatal("delegated directory lost")
	}
	_, err = plain.RunCommand(t.Context(), request, structs.ExecOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if last()["cmd"] != "printf" {
		t.Fatal(last())
	}
	for _, cwd := range []string{"relative", "/bad\x00path"} {
		if _, err := box.RunCommand(t.Context(), request, structs.ExecOptions{WorkingDirectory: cwd}); err == nil {
			t.Fatal("invalid directory accepted")
		}
	}
}

func TestDirectoryUsesPhysicalSymlinkTraversal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX symlinks")
	}
	root := t.TempDir()
	physical := filepath.Join(root, "physical")
	child := filepath.Join(physical, "child")
	lexical := filepath.Join(root, "lexical")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lexical, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(lexical, "link")
	if err := os.Symlink(child, link); err != nil {
		t.Fatal(err)
	}
	box := &Instance{}
	request, err := box.commandInDirectory(structs.RunCommandRequest{Command: "pwd", Arguments: []string{"-P"}}, link+"/..")
	if err != nil {
		t.Fatal(err)
	}
	if request.Command != "sh" {
		t.Fatal("expected SDK shell wrapper")
	}
	output, err := exec.CommandContext(t.Context(), "sh", request.Arguments...).Output() // #nosec G204 -- Runs the fixed SDK wrapper with a temporary test directory and literal pwd command.
	if err != nil {
		t.Fatal(err)
	}
	expected, err := filepath.EvalSymlinks(physical)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(output)) != expected {
		t.Fatal("logical directory traversal used")
	}
}
