# Clone a private GitHub repository

Create a sandbox, install Git if needed, and shallow-clone a private repository
into `/workspace/repo`. Run from the repository root after installing the SDK's
normal development prerequisites:

```sh
export CREATEOS_API_KEY="your-createos-api-key"
export GIT_REPO_URL="https://github.com/your-org/private-repo.git"
# Load GIT_ACCESS_TOKEN from your secret manager or environment.
go run ./examples/private-git-repository
```

Use a fine-grained GitHub personal access token scoped to the repository with
Contents: Read, or a GitHub App installation token with the same access. A classic
PAT with `repo` access also works. Tokens must be supplied by the caller; this
example does not mint installation tokens. Only credential-free GitHub HTTPS
repository URLs are accepted. Submodules and Git LFS objects are not downloaded.

The token is sent in command stdin and exposed to Git through a temporary
`GIT_ASKPASS` helper. It is absent from clone arguments, the helper's contents,
sandbox creation settings, and the saved origin URL. Credential storage and
HTTP redirects are disabled. Raw credentialed-command output is not logged.
The token is available to Git and its children and to the service handling the
command; use a trusted sandbox and avoid logging request bodies.

The helper is removed when the clone command exits, including on failure.
The sandbox is destroyed after the example, with a ten-minute requested lifetime
as a fallback for an interrupted client. The clock starts at first running or
assignment from the prewarmed pool; pause/resume does not extend it. Expiry
cleanup is asynchronous. Add further commands at the marked point in the source;
those commands do not receive the token.

A live run requires a private repository and GitHub access. Never commit tokens
or put them in the repository URL. Offline checks do not prove live repository
permissions or connectivity.

The CreateOS API endpoint must use HTTPS; HTTP overrides are rejected before
creating a sandbox or sending credentials. Empty repositories and dot-prefixed
repository names such as `.github-private` are supported.
