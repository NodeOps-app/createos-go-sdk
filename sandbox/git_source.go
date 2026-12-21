package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/NodeOps-app/createos-go-sdk/structs"
)

type preparedGitSource struct {
	url, username, password string
	depth                   int
	revision                string
}

func prepareGitSource(source *structs.GitSource, base string) (*preparedGitSource, error) {
	if source == nil {
		return nil, nil
	}
	api, err := url.Parse(base)
	if err != nil || api.Scheme != "https" {
		return nil, errors.New("git sources require an HTTPS CreateOS API URL")
	}
	if source.Type != "" && source.Type != "git" {
		return nil, errors.New("unsupported Git source type")
	}
	if strings.ContainsFunc(source.URL, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return nil, errors.New("invalid Git source URL")
	}
	parsed, err := url.Parse(source.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || strings.ContainsAny(source.URL, "?#") {
		return nil, errors.New("git sources require an HTTPS URL without credentials, query, or fragment")
	}
	if parsed.Hostname() == "github.com" {
		parts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
		if len(parts) != 2 || !gitName(parts[0]) || strings.HasPrefix(parts[0], ".") || !gitName(strings.TrimSuffix(parts[1], ".git")) {
			return nil, errors.New("invalid GitHub repository URL")
		}
		if !strings.HasSuffix(parsed.Path, ".git") {
			parsed.Path += ".git"
		}
	}
	username := source.Username
	if username == "" {
		username = "x-access-token"
	}
	if strings.ContainsAny(username+source.Password, "\r\n\x00") || (source.Username != "" && source.Password == "") {
		return nil, errors.New("git credentials must be single-line strings; username requires a password")
	}
	depth := source.Depth
	if depth == 0 {
		depth = 1
	}
	if depth < 1 || int64(depth) > 2147483647 {
		return nil, errors.New("git depth must be a positive 32-bit integer")
	}
	revision := ""
	if source.Revision != nil {
		revision = *source.Revision
		if !validGitRevision(revision) {
			return nil, errors.New("invalid Git revision")
		}
	}
	return &preparedGitSource{parsed.String(), username, source.Password, depth, revision}, nil
}

var gitNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func gitName(value string) bool {
	return value != "." && value != ".." && gitNamePattern.MatchString(value)
}

const gitSourceCloneScript = `set -eu
umask 077
command -v git >/dev/null
IFS= read -r CREATEOS_GIT_USERNAME
IFS= read -r CREATEOS_GIT_PASSWORD
export CREATEOS_GIT_USERNAME CREATEOS_GIT_PASSWORD
helper_dir=$(mktemp -d)
trap 'rm -rf "$helper_dir"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
cat > "$helper_dir/askpass" <<'ASKPASS'
#!/bin/sh
case "$1" in
  'Username for '*) printf '%s\n' "$CREATEOS_GIT_USERNAME" ;;
  'Password for '*) printf '%s\n' "$CREATEOS_GIT_PASSWORD" ;;
  *) exit 1 ;;
esac
ASKPASS
chmod 700 "$helper_dir/askpass"
unset GIT_CONFIG_COUNT GIT_CONFIG_PARAMETERS GIT_DIR GIT_WORK_TREE GIT_TEMPLATE_DIR
unset GIT_TRACE GIT_TRACE_PACKET GIT_TRACE_CURL GIT_CURL_VERBOSE
export GIT_ASKPASS="$helper_dir/askpass" GIT_TERMINAL_PROMPT=0 LC_ALL=C
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
mkdir -p /workspace
if [ -z "${3-}" ]; then
  git -c credential.helper= -c http.followRedirects=false clone --depth="$2" -- "$1" /workspace/repo
else
  mkdir /workspace/repo
  git -C /workspace/repo init --quiet
  git -C /workspace/repo remote add origin "$1"
  case "$3" in
    HEAD|refs/*)
      git -C /workspace/repo -c credential.helper= -c http.followRedirects=false fetch --depth="$2" --no-tags origin "$3"
      ;;
    *)
      is_commit=0
      case "$3" in
        *[!0-9a-fA-F]*) ;;
        *) case "${#3}" in 40|64) is_commit=1 ;; esac ;;
      esac
      if [ "$is_commit" = 1 ]; then
        git -C /workspace/repo -c credential.helper= -c http.followRedirects=false fetch --depth="$2" --no-tags origin "$3"
      else
        git -C /workspace/repo -c credential.helper= -c http.followRedirects=false fetch --depth="$2" --no-tags origin "refs/heads/$3" ||
          git -C /workspace/repo -c credential.helper= -c http.followRedirects=false fetch --depth="$2" --no-tags origin "refs/tags/$3"
      fi
      ;;
  esac
  git -C /workspace/repo checkout --quiet --detach FETCH_HEAD
fi
unset CREATEOS_GIT_USERNAME CREATEOS_GIT_PASSWORD
`

func initializeGitSource(ctx context.Context, instance *Instance, source *preparedGitSource, options structs.RequestOptions) error {
	options.DisableRetry = true
	if options.Timeout <= 0 {
		options.Timeout = 180 * time.Second
	}
	args := []string{"-c", gitSourceCloneScript, "createos-git-source", source.url, strconv.Itoa(source.depth)}
	if source.revision != "" {
		args = append(args, source.revision)
	}
	result, err := instance.RunCommand(ctx, structs.RunCommandRequest{
		Command: "sh", Arguments: args,
		StandardInput: source.username + "\n" + source.password + "\n",
	}, structs.ExecOptions{RequestOptions: options})
	if err == nil && result.Result.ExitCode == 0 && result.Result.ErrorMessage == "" {
		return nil
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	status := "sandbox destruction requested"
	if err := instance.Destroy(cleanup); err != nil {
		status = "cleanup failed, destroy it manually"
	}
	// Never wrap errors that could contain a credentialed request or Git output.
	return fmt.Errorf("git source initialization failed for sandbox %q; %s; check Git, CA certificates, and repository access", instance.ID(), status)
}

func validGitRevision(value string) bool {
	if value == "" || value == "@" || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "/") || strings.HasSuffix(value, "/") || strings.HasSuffix(value, ".") || strings.Contains(value, "..") || strings.Contains(value, "@{") {
		return false
	}
	for _, r := range value {
		if r <= 32 || r == 127 || strings.ContainsRune("~^:?*[\\", r) {
			return false
		}
	}
	for _, part := range strings.Split(value, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
