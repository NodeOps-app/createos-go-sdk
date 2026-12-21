package sandbox

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NodeOps-app/createos-go-sdk/structs"
)

func TestArchiveSourceBoundaryAndValidation(t *testing.T) {
	const signedURL = "https://example.test/repo.zip?signature=offline-value"
	var bodies []string
	client, err := NewClient(WithAPIKey("offline"), WithoutRetry(), WithHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(req.Body)
		bodies = append(bodies, string(raw))
		if strings.HasSuffix(req.URL.Path, "/exec") {
			var body structs.RunCommandRequest
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			if body.Command != "python3" || body.StandardInput != signedURL+"\n" || strings.Contains(strings.Join(body.Arguments, " "), signedURL) {
				t.Fatal("archive URL did not stay on stdin")
			}
			return jsonResponse(req, `{"status":"success","data":{"result":{"exit_code":0}}}`), nil
		}
		if strings.Contains(string(raw), "source") || strings.Contains(string(raw), "signature") {
			t.Fatal("source entered create body")
		}
		return jsonResponse(req, `{"status":"success","data":{"id":"sb-archive","status":"running"}}`), nil
	})}))
	if err != nil {
		t.Fatal(err)
	}
	source := &structs.ArchiveSource{URL: signedURL, StripComponents: 1}
	box, err := client.CreateSandbox(t.Context(), structs.CreateSandboxRequest{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	if box.WorkingDirectory() != "/workspace/repo" || len(bodies) != 2 {
		t.Fatal("missing directory default")
	}
	if strings.Contains(source.String(), "signature") {
		t.Fatal("signed URL logged")
	}
	var nilGit *structs.GitSource
	var nilArchive *structs.ArchiveSource
	for _, source := range []structs.SandboxSource{nilGit, nilArchive, structs.ArchiveSource{URL: "http://example.test/a.zip"}, structs.ArchiveSource{URL: signedURL, StripComponents: 33}, structs.ArchiveSource{URL: "https://user:pass@example.test/a.zip"}} { // #nosec G101 -- Invalid URL fixture, not real credentials.
		before := len(bodies)
		if _, err := client.CreateSandbox(t.Context(), structs.CreateSandboxRequest{Source: source}); err == nil {
			t.Fatal("invalid source accepted")
		}
		if len(bodies) != before {
			t.Fatal("allocation before validation")
		}
	}
	for _, revision := range []string{"", "@", "-flag", "/start", "end/", "end.", "a..b", "a@{b", "a:b", "a\\b", "a//b", ".start", "a/.part", "a/end.lock", "space value"} {
		if _, err := prepareGitSource(&structs.GitSource{URL: "https://example.test/repo.git", Revision: &revision}, "https://api.example.test"); err == nil {
			t.Fatal("invalid revision accepted")
		}
	}
}

func TestGitRevisionScriptChecksOutDetachedBranchTagAndCommit(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("Git not installed")
	}
	remote := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.CommandContext(t.Context(), git, args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git fixture: %v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "--quiet", remote)
	if err := os.WriteFile(filepath.Join(remote, "readme"), []byte("revision fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	run("-C", remote, "add", "readme")
	run("-C", remote, "-c", "user.name=Test", "-c", "user.email=test@example.test", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "fixture")
	run("-C", remote, "branch", "feature/nested")
	run("-C", remote, "branch", "tag")
	run("-C", remote, "branch", "+plus")
	run("-C", remote, "tag", "v1")
	sha := run("-C", remote, "rev-parse", "HEAD")
	for _, revision := range []string{"feature/nested", "v1", sha, "tag", "+plus"} {
		workspace := filepath.Join(t.TempDir(), "workspace")
		script := strings.ReplaceAll(gitSourceCloneScript, "/workspace", workspace)
		cmd := exec.CommandContext(context.Background(), "sh", "-c", script, "revision-test", "file://"+remote, "1", revision)
		cmd.Stdin = strings.NewReader("x-access-token\n\n")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("revision script failed: %v %s", err, out)
		}
		if actual := run("-C", filepath.Join(workspace, "repo"), "rev-parse", "HEAD"); actual != sha {
			t.Fatal("wrong commit")
		}
		if err := exec.CommandContext(t.Context(), git, "-C", filepath.Join(workspace, "repo"), "symbolic-ref", "-q", "HEAD").Run(); err == nil {
			t.Fatal("HEAD not detached")
		}
	}
}

func TestArchiveEffectiveScriptExtractsAndRejectsTraversal(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python3 not installed")
	}
	for _, name := range []string{"wrapper/readme.txt", "../outside"} {
		destination := filepath.Join(t.TempDir(), "repo")
		script := strings.ReplaceAll(archiveSourceScript, "/workspace/repo", destination)
		encoded, _ := json.Marshal(script)
		bootstrap := `import io,sys,urllib.request,zipfile
buffer=io.BytesIO()
with zipfile.ZipFile(buffer,'w') as archive:
 archive.writestr(sys.argv[1],b'archive fixture')
data=buffer.getvalue()
class Opener:
 def open(self,*args,**kwargs): return io.BytesIO(data)
urllib.request.build_opener=lambda *args: Opener()
sys.argv=['archive-source','1']
exec(` + string(encoded) + `)`
		cmd := exec.CommandContext(t.Context(), python, "-c", bootstrap, name)
		cmd.Stdin = strings.NewReader("https://example.test/archive.zip?signature=offline\n")
		output, err := cmd.CombinedOutput()
		if name == "../outside" {
			if err == nil {
				t.Fatal("unsafe archive accepted")
			}
			if strings.Contains(string(output), "signature") {
				t.Fatal("archive failure leaked URL")
			}
			continue
		}
		if err != nil {
			t.Fatalf("archive extraction: %v %s", err, output)
		}
		content, err := os.ReadFile(filepath.Join(destination, "readme.txt"))
		if err != nil || string(content) != "archive fixture" {
			t.Fatal("archive not extracted")
		}
	}
}

func TestArchiveFailureCleanupAndRedaction(t *testing.T) {
	for _, failure := range []string{"exit", "agent", "cleanup", "cancel"} {
		t.Run(failure, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			deleted := false
			client, err := NewClient(WithAPIKey("offline"), WithoutRetry(), WithHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodDelete {
					deleted = true
					if req.Context().Err() != nil {
						t.Error("cleanup inherited cancellation")
					}
					if failure == "cleanup" {
						return jsonResponse(req, `{"status":"error","message":"signed-url-value"}`), nil
					}
					return jsonResponse(req, `{"status":"success","data":{"status":"destroyed"}}`), nil
				}
				if strings.HasSuffix(req.URL.Path, "/exec") {
					if failure == "cancel" {
						cancel()
					}
					return jsonResponse(req, `{"status":"success","data":{"result":{"error":"signed-url-value"}}}`), nil
				}
				return jsonResponse(req, `{"status":"success","data":{"id":"sb-archive","status":"running"}}`), nil
			})}))
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.CreateSandbox(ctx, structs.CreateSandboxRequest{Source: structs.ArchiveSource{URL: "https://example.test/archive.zip?token=signed-url-value"}})
			if err == nil || !deleted || strings.Contains(err.Error(), "signed-url-value") {
				t.Fatalf("cleanup/redaction failed: %v", err)
			}
		})
	}
}
