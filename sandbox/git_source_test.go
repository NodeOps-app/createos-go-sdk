package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/NodeOps-app/createos-go-sdk/structs"
)

func TestGitSourceCreateOmitsConfiguration(t *testing.T) {
	password := "offline-source-test-value"
	calls := []string{}
	client, err := NewClient(WithAPIKey("offline"), WithBaseURL("https://api.example.test"), WithoutRetry(), WithHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.Method+" "+req.URL.Path)
		raw, _ := io.ReadAll(req.Body)
		if req.URL.Path == "/v1/sandboxes" {
			if strings.Contains(string(raw), password) || strings.Contains(string(raw), "source") {
				t.Fatal("source leaked into create payload")
			}
			return jsonResponse(req, `{"status":"success","data":{"id":"sb-source","status":"running"}}`), nil
		}
		var body structs.RunCommandRequest
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		if body.StandardInput != "x-access-token\n"+password+"\n" {
			t.Fatal("credentials missing from stdin")
		}
		if strings.Contains(strings.Join(body.Arguments, " "), password) {
			t.Fatal("password leaked into arguments")
		}
		if body.Arguments[len(body.Arguments)-2] != "https://github.com/team/.github-private.git" {
			t.Fatal("repository not normalized")
		}
		return jsonResponse(req, `{"status":"success","data":{"result":{"exit_code":0}}}`), nil
	})}))
	if err != nil {
		t.Fatal(err)
	}
	box, err := client.CreateSandbox(t.Context(), structs.CreateSandboxRequest{Source: &structs.GitSource{Type: "git", URL: "https://github.com/team/.github-private", Password: password, Depth: 2}})
	if err != nil {
		t.Fatal(err)
	}
	if box.WorkingDirectory() != "/workspace/repo" {
		t.Fatal("source directory missing")
	}
	if box.ID() != "sb-source" || len(calls) != 2 {
		t.Fatalf("unexpected result %v", calls)
	}
}

func TestGitSourceFailuresCleanUpAndRedact(t *testing.T) {
	for _, failure := range []string{"exit", "agent", "transport", "cleanup", "cancel"} {
		t.Run(failure, func(t *testing.T) {
			password := "offline-source-test-value"
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			deleted := false
			client, err := NewClient(WithAPIKey("offline"), WithoutRetry(), WithHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodDelete {
					deleted = true
					if req.Context().Err() != nil {
						t.Error("cleanup used canceled context")
					}
					if failure == "cleanup" {
						return nil, errors.New(password)
					}
					return jsonResponse(req, `{"status":"success","data":{"status":"destroyed"}}`), nil
				}
				if strings.HasSuffix(req.URL.Path, "/exec") {
					if failure == "cancel" {
						cancel()
						return nil, errors.New(password)
					}
					if failure == "transport" {
						return nil, errors.New(password)
					}
					if failure == "agent" {
						return jsonResponse(req, `{"status":"success","data":{"result":{"error":"offline-source-test-value"}}}`), nil
					}
					return jsonResponse(req, `{"status":"success","data":{"result":{"exit_code":1,"stderr":"offline-source-test-value"}}}`), nil
				}
				return jsonResponse(req, `{"status":"success","data":{"id":"sb-source","status":"running"}}`), nil
			})}))
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.CreateSandbox(ctx, structs.CreateSandboxRequest{Source: &structs.GitSource{URL: "https://github.com/team/repo.git", Password: password}})
			if err == nil || !deleted || strings.Contains(err.Error(), password) {
				t.Fatalf("cleanup/redaction failed: %v", err)
			}
			if failure == "cleanup" && !strings.Contains(err.Error(), "cleanup failed") {
				t.Fatal("cleanup failure not reported")
			}
		})
	}
}

func TestGitSourceValidation(t *testing.T) {
	valid := structs.GitSource{URL: "https://github.com/team/.github-private", Password: "offline-source-test-value"}
	prepared, err := prepareGitSource(&valid, "https://api.example.test")
	if err != nil || prepared.depth != 1 || !strings.HasSuffix(prepared.url, ".git") {
		t.Fatalf("valid source rejected: %v", err)
	}
	if strings.Contains(fmt.Sprint(valid), valid.Password) {
		t.Fatal("source string leaks password")
	}
	tooDeep := int64(2147483648)
	cases := []structs.GitSource{
		{URL: "http://github.com/team/repo"}, {URL: "https://user:pass@github.com/team/repo"}, // #nosec G101 -- Invalid URL fixture; these are not real credentials.

		{URL: "https://github.com/team/..git"}, {URL: "https://github.com/team/.git"}, {URL: "https://github.com/team/repo?"},
		{URL: "https://github.com/team/repo#"}, {URL: "https://github.com/team/repo\n"},
		{URL: valid.URL, Type: "zip"}, {URL: valid.URL, Depth: -1}, {URL: valid.URL, Depth: int(tooDeep)},
		{URL: valid.URL, Username: "name"}, {URL: valid.URL, Password: "bad\nvalue"},
	}
	for _, source := range cases {
		if _, err := prepareGitSource(&source, "https://api.example.test"); err == nil {
			t.Fatal("invalid source accepted")
		}
	}
	if _, err := prepareGitSource(&valid, "http://localhost:8080"); err == nil {
		t.Fatal("HTTP API accepted")
	}
	client, err := NewClient(WithAPIKey("offline"), WithBaseURL("http://localhost:8080"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.CreateSandbox(t.Context(), structs.CreateSandboxRequest{Source: &valid}); err == nil {
		t.Fatal("factory bypassed preflight")
	}
	if _, err := client.CreateSandbox(t.Context(), structs.CreateSandboxRequest{Source: &valid, SnapshotID: "snap-test"}); err == nil {
		t.Fatal("snapshot/source accepted")
	}
}

func TestAskpassPromptPrefixes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX sh")
	}
	helper := strings.Split(strings.Split(gitSourceCloneScript, "<<'ASKPASS'\n")[1], "\nASKPASS")[0]
	for _, item := range []struct{ prompt, answer string }{{"Username for 'https://Username.example.test':", "UsernameBot"}, {"Password for 'https://UsernameBot@Username.example.test':", "offline-value"}} {
		command := exec.CommandContext(t.Context(), "sh", "-c", helper, "askpass-test", item.prompt)
		command.Env = append(os.Environ(), "CREATEOS_GIT_USERNAME=UsernameBot", "CREATEOS_GIT_PASSWORD=offline-value")
		output, err := command.Output()
		if err != nil || strings.TrimSpace(string(output)) != item.answer {
			t.Fatalf("incorrect prompt answer: %v", err)
		}
	}
	command := exec.CommandContext(t.Context(), "sh", "-c", helper, "askpass-test", "Unexpected Username Password")
	output, err := command.Output()
	if err == nil || len(output) != 0 {
		t.Fatal("unexpected prompt accepted")
	}
}
