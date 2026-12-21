# Changelog

Notable changes to the CreateOS Go SDK are recorded here. Versions follow the
repository's Git tags.

## 0.2.0 (unreleased)

- Add HTTPS TAR/ZIP archive sources with stdin-only URLs, bounded extraction,
  and initialization cleanup.
- Add Git branch, tag, and full-commit revisions with detached checkouts.

## [Unreleased]

### Added

- Default source-created handles to `/workspace/repo` for buffered commands,
  streams, and managed processes; add SDK-side per-command directory overrides.
- Add create-time Git sources with credential-safe cloning and cleanup on initialization
  failure. Prepare the `0.1.0` minor release.
- Optional sandbox expiry through `CreateSandboxRequest.TimeoutMinutes`, with
  `ExpiresAt` response fields and an optional final-minute SIGTERM warning.
- Checkpoint create, list, restore, and delete operations scoped to
  a running sandbox through `Instance.Checkpoints()`.
- Reusable disk and full snapshot create, get, list, and delete operations,
  plus sandbox restoration through `CreateSandboxRequest.SnapshotID`.
- Sandbox labels on create and response models, AND-matched label filtering in
  `ListSandboxes`, and label merging through `Instance.SetLabels`.

### Fixed

- Redact plaintext sandbox access tokens from formatted response output to
  prevent accidental disclosure in logs. The plaintext remains available through
  `SandboxAccessTokenCreateResponse.Token` for the caller to use.

### Changed

- Set the next minor release User-Agent to `createos-go-sdk/0.1.0`.

## [0.0.6] - 2026-09-19

### Added

- Sandbox access token create, inspect, rotate, and disable methods on
  `Instance`, with separate plaintext and metadata response types. A
  `WithAccessToken` handle runs sandbox operations using the delegated token.

## [0.0.5] - 2026-09-16

This release publishes the current SDK under a new immutable module version.
There are no API or behavior changes from v0.0.4.

## [0.0.4] - 2026-09-16

### Added

- Release changelog for the Go SDK, linked from the README and contributing
  guide.

## [0.0.3] - 2026-09-16

### Changed

- `NewClient()` now reads `CREATEOS_API_KEY` as its only API key environment
  variable. Set that variable in existing deployments or pass `WithAPIKey`.
- Updated the README with the SDK list, authentication details, and a command
  for running the hello-world example.

## [0.0.2] - 2026-09-09

### Added

- Per-request timeouts for file uploads and downloads. Download timeouts remain
  active while the response body is read.

## [0.0.1] - 2026-09-09

### Added

- Initial Go SDK for sandbox lifecycle, command execution, file transfer,
  ingress, networks, templates, managed processes, and desktop control.
- Runnable examples and development checks.

[Unreleased]: https://github.com/NodeOps-app/createos-go-sdk/compare/v0.0.6...HEAD
[0.0.6]: https://github.com/NodeOps-app/createos-go-sdk/compare/v0.0.5...v0.0.6
[0.0.5]: https://github.com/NodeOps-app/createos-go-sdk/compare/v0.0.4...v0.0.5
[0.0.4]: https://github.com/NodeOps-app/createos-go-sdk/compare/v0.0.3...v0.0.4
[0.0.3]: https://github.com/NodeOps-app/createos-go-sdk/compare/v0.0.2...v0.0.3
[0.0.2]: https://github.com/NodeOps-app/createos-go-sdk/compare/v0.0.1...v0.0.2
[0.0.1]: https://github.com/NodeOps-app/createos-go-sdk/tree/v0.0.1
