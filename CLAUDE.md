# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

`omnishell` is a single static Go binary that applies terminal configuration
(shell plugins/settings) on macOS and Linux in a modular, declarative,
reversible way. Users list enabled *modules* in `~/.config/omnishell/config.toml`;
`omnishell apply` installs each module's packages, renders its shell template,
and writes everything into one tool-managed `init.zsh` / `init.bash` sourced
from the user's rc file via a single marker block. See README.md for the full
user-facing command reference, on-disk layout, and safety model — don't
duplicate it here. Non-obvious design rationale and deferred ideas are in
docs/design-decisions.md.

## Commands

```sh
make build   # go build with version ldflags -> ./omnishell
make test    # go test ./... -race -count=1
make vet     # go vet ./...
make lint    # golangci-lint as pinned in .golangci-lint-version (same as CI), run with go.mod's Go toolchain
```

Run a single test: `go test ./internal/engine/... -run TestApply_Foo -v`

E2E: `test/e2e/run.sh` builds the binary and runs a real
init→enable→apply→doctor→rollback→remove→uninstall cycle against a throwaway
sandbox `HOME` (`mktemp -d`), so it runs either unprivileged (macOS runner) or as
root (minimal distro container); CI does both per-OS. Package installs still hit
the real system, so only run it in a disposable environment.

CI (`.github/workflows/ci.yml`) runs vet, race tests (with a coverage summary
in the job output), lint, and `govulncheck` on every push/PR; a build job
compiles for ubuntu+macos and runs `omnishell version` on ubuntu. `.github/dependabot.yml`
opens grouped weekly `gomod` / `github-actions` update PRs.
`ci.yml` (`test`, `vuln`, both `build` legs) and `docs-drift.yml` run on
a local self-hosted Docker runner (labels `self-hosted, local, docker, debian`,
ephemeral, one job at a time). The public repo and the runner's mounted Docker
socket make fork code a host risk, so those jobs fall back to `ubuntu-latest`
for every PR whose head repo is not this one (a deleted fork counts too, so the
check fails closed); keep "Require approval for all outside collaborators"
enabled in the repo's Actions settings.
The macOS `build` leg cross-compiles there with `GOOS=darwin`.
Everything else stays GitHub-hosted, each with a reason in its workflow:
the `e2e.yml` distro matrix wants clean hosts and its macOS job installs real
packages,
`release.yml` holds the release secrets, `fallback-tags.yml` is a nightly cron,
`dependabot-review.yml` (requests the owner as reviewer on Dependabot PRs)
holds a write token and needs no checkout.
There is no automatic offline fallback: with the runner offline its jobs wait
in the queue, so switch `runs-on` back to `ubuntu-latest` if it stays down.
Releases are tagged (`vX.Y.Z`, on a commit that is on `main`: `release.yml`
refuses any other tag) and built via GoReleaser (`.goreleaser.yaml`),
which also pushes a formula to the `JtheGunner/homebrew-tap` repo (needs
`HOMEBREW_TAP_GITHUB_TOKEN`). `install.sh` downloads the matching release
tarball and verifies its checksum before extracting. The GoReleaser
`before` hook runs `make dist-assets` to generate bash/zsh completions and
man pages (hidden `omnishell docs man <dir>`, via `cobra/doc`); they ride in
the archives and the Homebrew formula, and `install.sh` best-effort-installs
them into `$XDG_DATA_HOME`.

## Architecture

Execution flows top-down through these packages; understanding the flow across
files matters more than any single file:

1. **`internal/cli`** — Cobra commands (one file per subcommand). Each command
   loads config/lockfile, builds an `engine.Engine`, calls one engine method,
   and maps the returned error to an exit code via `ClassifyError`
   (`internal/cli/exit.go`). Exit codes: `0` ok, `1` application error,
   `2` config/schema error, `3` drift (`doctor` only).

2. **`internal/engine`** — the orchestrator, holding all injected dependencies
   (`platform.Info`, `module.Registry`, `pkgmgr.Manager`/`Runner`, clock,
   stdout/stderr, a `Prompt` func). Everything is a method on `Engine` so tests
   can inject fakes instead of touching the real filesystem/network/shell.
   - `plan.go`: `ComputePlan` — pure function from `(Engine, config, lockfile)`
     to a `Plan` describing what would change. No side effects.
   - `apply.go`: `Apply` — the only place that mutates disk/packages. Order
     matters: compute plan → check idempotent no-op → prompt → **hand-edit
     guard** (must run before any package install / hook, so a tampered init
     file aborts before anything sudo-touches the system) → install packages →
     run check hooks → render → backup → write init files atomically → update
     rc marker block → write lockfile.
   - `doctor.go` / `remove.go` / `uninstall.go`: read-mostly / narrower mutating
     operations built on the same plan machinery.
   - Degradation is a first-class state threaded through Plan → apply →
     lockfile → doctor, not an exception: a module can be "degraded" (e.g. no
     package manager found) and still get a snippet section, but the CLI must
     still exit non-zero (`ErrDegraded`).

3. **`internal/module`** — manifest schema (`manifest.go`), option
   validation (`options.go`), and the `Registry` (`registry.go`) that merges
   built-in modules (compiled in via `modules.FS()`, a malformed one is a hard
   build error) with user modules from `~/.config/omnishell/modules/<id>/`
   (a malformed user module is skipped and reported via `Registry.Malformed()`,
   never fatal). A user module with the same id as a built-in **overrides** it
   (`Registry.Overrides()`); `doctor` flags this.

4. **`internal/graph`** — topological sort of active modules by `requires`
   (hard dependency, missing one is a config error) and `after` (soft ordering
   hint, ignored if the target isn't active). Deterministic: ties broken by
   sorted id, so output ordering never depends on map iteration.

5. **`internal/config`** — loads/saves `config.toml` and implements the
   `enable`/`disable`/`set` edits (`edit.go`), validating option values against
   a module's schema before writing. Every command except `apply`/`remove`/
   `uninstall` only touches this package.
   `omnishell config sync` (`internal/cli/config.go`, logic in
   `internal/configsync`) is the one command that rewrites more than a line of
   `config.toml`: `Plan` compares the file with the registry's option schemas,
   `Apply` edits the lines (new options as commented defaults, stale options and
   module tables removed, everything else untouched) and re-checks that the
   result parses; the CLI takes a `backup.Session` (kind `config-sync`) first so
   `rollback` can restore the file.
   The rules shared by `enable`/`disable`/`set`/`list` (unknown-id, shell
   compatibility, option validation, the per-module view) live in
   `internal/modedit`; the CLI commands are thin callers of it.

6. **`internal/platform`** — detects OS (macos/linux) and which shells
   (zsh/bash) are present/managed on the current machine; feeds both
   `ComputePlan` (module platform/shell filtering) and package-manager
   detection.

7. **`internal/render`**, **`internal/initfile`**, **`internal/rcfile`** —
   template rendering per module, assembling the marked sections into one
   `init.<shell>` file (with content hash for drift detection), and inserting/
   removing the single rc-file marker block, respectively.

8. **`internal/pkgmgr`** — `Manager` interface implemented per package manager
   (brew/apt/dnf/pacman/zypper/apk), detected via `DetectManager` in OS-specific
   priority order, plus a `git`-clone-based fallback (`gitfallback.go`) used
   when a module has no package for the detected manager, or
   `Manager.Available` reports the repositories cannot provide the package
   (`ComputePlan` probes only when the module has a fallback; a failed probe
   means "unknown" and keeps the package path). With no manager detected, a
   module that lists no manager packages (fallback only, like `ble-sh`) still
   plans its fallback, which needs the `Runner` and not a manager; a module
   that does list manager packages is degraded instead.
   A fallback's `requires` (`"cargo>=1.85"`, `"cmake"`) is probed via the
   `Runner` inside `InstallGitFallback`, before the clone — never in `ComputePlan`.
   A fallback's optional `ref` pins the clone to a tag or branch; every
   built-in fallback must set one (`modules/builtin_test.go` enforces it).
   `ValidFallbackRef` rejects `refs/`, `pull/`, `merge-requests/`, `changes/`
   prefixes and hex object ids; `UpdateGitFallback` fetches tag, then branch.
   The lockfile records the ref a clone was built from (`fallback_ref`);
   `ComputePlan` compares it with the manifest's `ref` (no git probe) and plans
   an update, which `UpdateGitFallback` performs unless the clone has tracked
   local changes or is not a git clone (declined refs are recorded as
   `fallback_skipped_ref`). A failed update never degrades the module, and
   `--no-packages` keeps the recorded refs (`ModulePlan.PackagesPlanned`).
   A fallback can instead be `type = "release"` (`release.go`): a pinned,
   SHA-256-verified binary per `(os, arch)` asset, downloaded through the
   injectable `Downloader` and renamed into `{{.VendorDir}}/bin`. `ComputePlan`
   walks a module's fallbacks in order (`selectFallback`) and takes the first
   usable one, so the order is system package → release → git; an unsupported
   architecture reaches the git entry. A failed first install or a checksum
   mismatch degrades the module (any other failed update keeps the working
   binary) and never falls through to the build. The lockfile records
   `fallback_kind` (`git`/`release`; a ref without a kind counts as git) and
   `fallback_sha256`, and a changed pin re-installs. A git build recorded at the
   pinned ref is adopted (its binary stays) and its leftovers (`leftovers.go`:
   source tree, this crate's `.crates.toml`/`.crates2.json` entries) are removed
   only with filesystem evidence that they are ours; the plan lists them.
   A fallback's optional `replaces` names the manager packages it stands in
   for: `planPackages` then uses it only when one of those is unavailable and
   keeps every other missing package on the manager path (`modern-aliases`
   does this for `eza`). Without it a fallback replaces the whole package list.
   All shelling out goes through the injectable `Runner` interface — tests use
   `mock.go`, never real `exec.Command`.

9. **`internal/lockfile`**, **`internal/backup`**, **`internal/atomicfile`** —
   idempotency/drift-detection state, pre-write timestamped backups, and
   atomic (temp file + rename) writes. Every disk write to an rc file or init
   file goes through backup then atomicfile — never write these directly.

10. **`modules/builtin/<id>/`** — one folder per built-in module: `manifest.toml`
   + `zsh.tmpl`/`bash.tmpl` + optional `hooks/`, embedded via `modules/embed.go`.
   This is the reference shape for user-authored modules too — see
   `docs/writing-a-module.md` for the manifest schema and template context.

11. **`internal/tui`** — the Bubble Tea v2 module browser behind
   `omnishell tui` (`charm.land/bubbletea/v2`, `charm.land/lipgloss/v2`). It
   imports neither `cli` nor `engine`: everything comes through its `Backend`
   interface, which `internal/cli/tui.go` implements over `modedit` and the
   engine. The command refuses a non-terminal and a missing or malformed config
   before the screen is taken over.
   `Update` stays free of I/O: toggling returns a `tea.Cmd` that writes through
   `modedit.Enable`/`Disable` and then re-reads only the module statuses
   (`Backend.Statuses`; `Modules` probes the package manager and takes seconds),
   one write at a time. The options screen (`o`) reads `Backend.Options`
   (config.toml and the manifest only, so it is cheap) and writes through
   `Backend.SetOption`, which is `modedit.SetOption`: bool and enum options
   change on one key press, string and int options are typed and validated on
   enter (a rejected value keeps the typed text), list options are shown but not
   editable. The header's change count includes options whose value differs from
   the first value the screen showed. The plan screen (`a`) asks `Backend.Plan`,
   which is `Engine.Preview`: the plan text plus apply's own "nothing to do"
   rule, so the screen never promises a change apply would not make. `y` or
   Enter only sets `Result.ApplyRequested` (and only while the plan is on
   screen); once the UI has closed, `internal/cli/tui.go` runs the real apply
   command (`handOffToApply`), so its prompt, sudo and exit codes
   stay the gate. The UI's own engine is built with `io.Discard` writers,
   because the runner copies package-manager output to them and the UI owns the
   terminal.
   Any text that comes from a backend or a manifest (module fields, plan text,
   error messages) must go through `sanitize` (`modedit.Clean`, which `omnishell
   list` uses too) before it is drawn. Rendering
   tests compare `View().Content` (styling stripped) with golden files in
   `internal/tui/testdata`; regenerate them with
   `go test ./internal/tui -run Golden -update` and review the diff by eye.

12. **`internal/registry`** — verifies a remote registry's signed `index.toml`
   (`FetchIndex`, injectable `HTTPClient`; design in docs/design-decisions.md).
   The signature is checked before parsing; `registry-state.json` (last seen
   `sequence` per URL) is written via `atomicfile` only after all checks pass,
   an unreadable file aborts, and it is never part of a `backup.Session`.
   It imports neither `cli` nor `engine`. `omnishell registry install`
   (`internal/cli/registry.go`, preview in `registry_preview.go`, escaping in
   `escape.go`) is its caller: HTTP client, downloader, clock and the terminal
   check are injected through `RegistryDeps`. `omnishell registry update`
   (`registry_update.go`, own line diff in `registry_diff.go`) reuses
   `selectCandidateWith`; `internal/engine` must never import this package or
   `modarchive` (a test enforces it). The preview reads the files that
   `modarchive.Install` then swaps in; keep it that way (no second extraction).

### Key invariants to preserve when touching engine/apply code

- Nothing touches the real system except `apply`, `remove`, `uninstall` (and
  `init`'s one-time rc insertion). Every other command only reads or edits
  `config.toml`.
- The hand-edit guard in `Apply` must run before package installation and
  before any hook execution — it's the abort point for "don't touch a system
  a human has hand-modified."
- Init files are only swapped in atomically at the very end of `Apply`; an
  aborted run must leave prior on-disk state intact.
- `ComputePlan` must stay side-effect-free — `doctor` and the apply dry-run
  path both depend on being able to call it without mutating anything.
