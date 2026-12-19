# Design decisions and deferred ideas

Rationale that is not obvious from the code, and ideas that were considered but
not built. For how the features work, see the [README](../README.md),
[CONTRIBUTING.md](../CONTRIBUTING.md) and [writing-a-module.md](writing-a-module.md).

## Release-binary fallback

- **No distro-specific apt repository for `mise`.** A pinned release binary
  works on apt, dnf, zypper and apk without sudo or key management. A
  per-distro repository would sit outside the `Manager` model.
- **The SHA-256 pins an artifact, it does not authenticate upstream.** It
  guarantees that the binary is the one the maintainer reviewed. Signature
  schemes (SLSA, minisign) are deliberately not verified.
- **The checksum comes from the GitHub release `digest` field**, because it is
  the only checksum source all supported upstreams provide.

## Rollback

- **Rollback overwrites hand-edited files on purpose.** There is no hand-edit
  guard, because restoring a known state is the point.
- **`config.toml` is not part of the snapshot.** After a rollback it may
  disagree with the restored state; `doctor` reports that as ordinary drift.
- **A rollback takes its own pre-rollback snapshot**, so it can be undone.
- **`uninstall --purge` snapshots live in a temp directory** and are not
  covered by `rollback`.

## Doctor

- Unknown and malformed modules are reported at `notice` severity so they do not
  cause exit code 3, consistent with the `module-override` notice.

## Non-shell files

- **omnishell writes only its init files and the rc marker block.** Modules
  must not create or edit other files such as `~/.gitconfig`.
- **Why:** backup, rollback, `doctor` and drift detection are built around the
  init files. Extending them to arbitrary third-party config files would mean
  merging with hand-written content and owning its format, which is a larger
  and riskier surface than the benefit.
- **Consequence for `delta`:** the module sets `GIT_PAGER` from the shell
  environment. It is only exported when `delta` is on `PATH` and `GIT_PAGER` is
  unset, so existing user settings win. `GIT_PAGER` overrides `core.pager`
  without editing it. `interactive.diffFilter` (for `git add -p`) cannot be
  set through the environment and is left to the user.
- **Exception: `zsh-edit-select` terminal setup.** The plugin only works once
  the terminal sends its key sequences to the shell. omnishell does not write
  those files itself: the module's `install` hook runs the plugin's own
  installer (`--mode integrate --terminals <list>`) for the terminals the user
  switched on through the `terminal_*` options. The installer owns the format
  and the files (for Ghostty a block in `ghostty.local` plus one import line).
  Consequences: backups, `rollback` and `doctor` do not cover these files; the
  installer keeps its own backup, and its uninstaller removes the blocks.
  `omnishell remove` leaves them in place. The `check` hook records the plugin
  commit and the terminal list in `zsh-edit-select.terminals` in the config
  dir, so the installer runs again only when either changes, and a failing
  installer degrades the module and leaves no record, so the next `apply`
  retries. The options are bools because the TUI and `omnishell set` edit
  those but not lists.

## Self-update

`omnishell self-update` (`internal/selfupdate`) mirrors `install.sh`:

- **Latest version:** the tag comes from the `Location` header of
  `github.com/JtheGunner/omnishell/releases/latest`, which is never followed
  and must stay on the requested host. No REST API, so no rate limit.
- **Verification:** the archive `omnishell_<os>_<arch>.tar.gz` (armv6/armv7 on
  Linux) and `checksums.txt` come from the release download URL over HTTPS
  (the shared `pkgmgr.Downloader`). The SHA-256 must match before anything is
  extracted; only the `omnishell` member is read, with a size limit, and an
  archive with absolute or `..` entries is rejected.
- **Replacement:** the binary is written to a temp file in the running binary's
  own directory, given the old file's mode and renamed over it. Any error
  removes the temp file and leaves the old binary untouched. That temp file is
  also the writability probe, so a read-only directory fails before any
  download. There is no sudo and no escalation.
- **Homebrew:** a symlink-resolved path with a `Cellar` segment, or under
  `/opt/homebrew/`, `/usr/local/Cellar/` or `/home/linuxbrew/.linuxbrew/`, is
  not replaced; the command prints `brew upgrade jthegunner/tap/omnishell`
  and exits 0.
- **Versions:** only a strictly newer semver tag updates. A binary that is
  ahead of the latest release counts as up to date. A development build
  (`dev` or no semver) never replaces itself, but `--check` still prints the
  latest tag.
- **Not covered:** background updates and module updates.

## Remote module registry (`registry install`, `registry update` and the `doctor` check implemented)

Modules come from the binary (built-in) and `~/.config/omnishell/modules/`.
A remote registry would add a third source. A module's `zsh.tmpl` / `bash.tmpl`
is shell code that runs in every new shell, so a registry is a code-distribution
channel: authenticity and honesty about residual risk matter more than
convenience. This section records the design. Built so far: the
`[registries]` config tables, `internal/registry` (fetches the index and checks
signature, expiry, sequence and content), `internal/modarchive`, the hooks gate,
`omnishell registry install` with its preview, `registry update` and the
`doctor` check.

- **Hosting:** this project operates no registry. A registry is any HTTPS
  location that serves a signed `index.toml` and one archive per module
  version. The user adds it explicitly (`[registries]` in `config.toml`); there
  is no default registry.
- **Authenticity:** the index is signed with Ed25519 (detached
  `index.toml.sig`; the algorithm is in the Go standard library, so no new
  dependency). The user pins the registry's public key in `config.toml` next to
  its URL: trust comes from explicit configuration, never from first use. The
  index lists each archive's SHA-256. The archive is verified against its index
  entry before anything is extracted; a failed signature or checksum stops the
  install and leaves existing module directories untouched.
- **Replay, downgrade, freeze:** the signed index carries a monotonically
  increasing `sequence` and an `expires` timestamp. A client rejects an index
  with a lower sequence than the last one it saw, an expired index, and an
  archive whose version is lower than the installed one unless the user asks
  for it. Without this a stale but validly signed index could serve an
  archive with a known vulnerability.
- **Where the last seen `sequence` lives:** in its own file,
  `~/.config/omnishell/registry-state.json`, keyed by registry URL and written
  atomically once an index has passed the signature, sequence and expiry checks.
  Not in `state.lock.json`: `rollback` restores the lockfile and would lower the
  recorded sequence, which reopens the replay window. `rollback`
  must therefore never restore the new file. Without an entry (first contact, or after
  `uninstall --purge`) any validly signed, unexpired index is accepted. An
  unreadable file stops `registry install` and `registry update` instead of
  counting as empty. If a stolen key was used to publish a very high sequence,
  the user replaces the pinned key and deletes the registry's entry by hand.
- **Index validation:** module ids must match the manifest id pattern and are
  never used as a path unless they do. Archive URLs are relative to the registry
  URL, HTTPS only, and must stay on the registry's host (no redirect to another
  host).
- **Archive extraction:** this is new code. `internal/selfupdate` reads a
  single member into a writer and is not enough: a module archive holds several
  files. Rules: extract into a temp directory next to the target, accept only
  regular files named `manifest.toml`, `*.tmpl` and `hooks/*` (no symlinks, no
  hardlinks, no devices), reject absolute and `..` names, cap file count and
  total size, then swap the directory in with a rename.
- **Key management:** owned by whoever runs a registry. A registry may publish
  several keys so users can rotate without a flag day (add the new key, then
  drop the old one). There is no remote revocation: a compromised key means
  every user edits their config. This is a known limit of pinning without a
  central authority.
- **Storage and ownership:** an installed module is copied to
  `~/.config/omnishell/modules/<id>/` with a `.registry.toml` record (registry
  URL, version, archive SHA-256, the SHA-256 and executable bit of every
  installed file, install-time choices). That file is also the
  proof of ownership: `registry install` and `registry update` only replace a
  directory that has a matching `.registry.toml`. An id that exists as a
  hand-written local module is refused, so a registry can never overwrite local
  work.
- **`.registry.toml` format:** strict TOML, unknown keys rejected (parsed by
  `module.ParseRegistryMeta`). Keys: `registry_url` (https), `version`,
  `archive_sha256` (64 lowercase hex), a `[decisions]` table with `allow_hooks`
  (bool, default `false`), and one `[[files]]` entry per installed file with
  `path` (clean, relative, slash-separated, not `.registry.toml`), `sha256`
  and `executable`. A module folder with a valid record loads as a registry
  module; a broken one is skipped and reported by `Registry.Malformed()`.
  The gate is in place already: `ComputePlan` drops the fallbacks of a module
  without `allow_hooks`, and its hooks are hidden (`Module.HasHook` is false),
  so the restriction holds before `Apply` and its hand-edit guard. The gate
  comes before `registry install` exists, so there is never an install without it.
- **Built-in id collision:** refused unless the user passes `--override`. The
  existing override rule (`Registry.Overrides()`) and the `doctor` notice then
  apply unchanged.
- **Privileges, honestly:** a registry module can ship arbitrary shell
  snippets, packages (installed with the package manager, possibly via sudo),
  hooks and fallbacks. Snippets cannot be restricted: they are the module. So
  `--allow-hooks` is a speed bump for hooks and git/release fallbacks, not a
  sandbox, and the doc and the CLI must say so. Before the user confirms an
  install or an update, omnishell prints the packages, hooks, fallbacks and the
  full text of the templates (for an update, a diff against the installed
  copy).
- **Preview shows hidden characters:** control characters other than newline and
  tab, Unicode format characters (bidi controls, zero-width characters) and
  invalid UTF-8 bytes are printed as visible escapes such as `\x1b` or
  `\u202e`, and a warning line gives their number per file, because a template
  can also contain the literal text `\x1b`. `modedit.CleanLines` is not used
  here: it replaces control characters and bidi embeddings, overrides and
  isolates with a space and lets zero-width characters through. That is right
  for a label but would hide from the user what they are about to install. The
  preview reads the same extracted files that are then moved into place.
- **Enforcing the hooks gate:** unlike a plain user module this needs a new code
  path. The module registry loads `.registry.toml`, marks the module as remote
  and, unless hooks were allowed, drops its hooks and fallbacks when the plan is
  computed, so the restriction is in place before `Apply` and its hand-edit
  guard. `registry update` keeps the recorded choice and asks again if the new
  version adds hooks or fallbacks the old one did not have.
- **Integrity after install:** the init-file hand-edit guard and `rollback` do
  not cover `modules/<id>/`; rollback restores init files, the rc file and the
  lockfile. A tampered local copy of a registry module would go unnoticed, so
  `doctor` compares each registry module's directory with the per-file hashes in
  `.registry.toml` and reports changed, missing and extra files as drift (exit
  code 3). The archive SHA-256 cannot serve here, because it covers the packed
  archive and not the extracted directory. This finds accidental edits and
  partial writes. It is not protection against an attacker with write access to
  the directory, who can change `.registry.toml` as well. A module whose
  `.registry.toml` is malformed is skipped and reported like any malformed user
  module; it is never loaded as a plain local one, which would lift the hooks
  gate. Known limit: if `.registry.toml` is deleted, the directory looks like a
  hand-written local module, so the hooks gate and this check no longer apply to
  it. Rolling a module back to an older version is `registry install` of that
  version, not `rollback`.
- **`registry install` as built** (`internal/cli/registry.go`):
  `omnishell registry install <id>` fetches the verified index of every
  registry in `[registries]` (`--registry <name-or-url>` limits it) and takes
  the newest semantic version of the id (`--version <v>` picks one; versions
  that cannot be ordered must be picked explicitly). If more than one registry
  offers the id, it stops with exit 1 and lists them; there is no interactive
  choice. It then downloads and checks the archive, extracts it once into a temp
  folder next to the target (`modarchive.Extract`), prints the preview from
  those files, asks, writes `.registry.toml` into the temp folder and swaps it
  in (`modarchive.Install`). Nothing in `modules/` changes before the swap, so
  a failed signature, checksum or extraction leaves existing folders alone.
  Rules: a folder without a valid `.registry.toml` for the same registry URL is
  never replaced; a built-in id needs `--override`; an older or incomparable
  version than the installed one needs `--allow-downgrade`; the same version may
  be installed again (repair) and replaces only a folder that has the matching
  record; hooks and fallbacks run only with `--allow-hooks`, otherwise the
  module is installed with `allow_hooks = false` and the preview says they will
  not run. `--yes` skips only the confirmation and still prints the preview; it
  never turns on `--allow-hooks`, `--override` or `--allow-downgrade`. Without
  `--yes` the command needs a terminal on stdin and aborts before any network
  access otherwise. The preview shows every extracted file in full, including
  `manifest.toml` and hook scripts, escaped by `cli.Escape` (control characters,
  every non-graphic or Default_Ignorable code point, unusual spaces, invalid
  UTF-8). Each content line is printed behind a line-number gutter
  (`   12 | ...`), so a file cannot forge a header, footer or "will run"
  verdict. Rows are hard-wrapped at 80 display columns whatever the real
  terminal width is (a terminal's own wrap would start a row at column 0 and
  could hide a forged line there); every continuation row repeats the gutter
  without a number, and the per-file warning also counts lines longer than the
  content width (72) and runs of 20 or more spaces. Strings from the index or
  manifest in omnishell's own lines are escaped to one line and wrapped the
  same way; error messages and the confirmation question are escaped as well. Versions must match `[0-9A-Za-z][0-9A-Za-z.+-]*`, at
  most 64 characters (`module.ValidVersion`); the index parser rejects others
  (`registry.ErrVersion`). The manifest must name the requested id and the
  index's version.
- **Known gaps of `registry install`:** there is no command to remove a registry
  module. Do it by hand: `omnishell disable <id>`, `omnishell apply`, then delete
  `modules/<id>/`. A registry that is down or has an invalid signature stops the
  command even if another registry would offer the id (use `--registry`). The
  preview is a human check: it cannot tell harmless from harmful shell code, and
  a local attacker who can write to `modules/` between preview and swap is out
  of scope.
- **`registry update` as built** (`internal/cli/registry_update.go`,
  `registry_diff.go`): `omnishell registry update <id>` reads the module's
  `.registry.toml` (a folder without a valid one is never replaced) and asks only
  the registries in `[registries]` whose URL equals the recorded `registry_url`,
  so an update never switches source; `--registry` can only narrow that set, and
  a recorded registry that is no longer configured is an error. It takes the
  highest version that is strictly newer than the installed one. Nothing newer is
  "up to date" (exit 0, nothing changed); versions that cannot be compared with
  the installed one are never installed, and if only such versions exist the
  command fails with a pointer to `install --version ... --allow-downgrade`.
  There is no `--version` and no `--allow-downgrade`. Like `install`, it checks
  for a terminal (or `--yes`) before any network access. The folder is compared
  with the recorded hashes first (`module.RegistryFolderChanges`, shared with
  `doctor`): any changed, missing or additional file stops the command with
  exit 1 unless `--discard-local-changes` is given (`--yes` never implies it).
  The record keeps only hashes, so the "installed version" side of the diff is
  the on-disk content of every file that still matches its hash; a locally
  edited or deleted file is shown in full as new content, never diffed against
  the edit. The preview is the install preview without the file bodies (header,
  packages, fallbacks, hooks), the hooks that are new, then per file a line diff
  (own LCS, 3 lines of context, no dependency; a huge changed middle falls back
  to remove-all/add-all). Diff rows sit behind the same non-forgeable gutter
  (`%4d` line number, a `+`/`-`/space marker, `| `), are escaped and hard-wrapped
  at 80 columns with the continuation gutter. Approval: `allow_hooks` is kept.
  New means a hook file name that the record does not list, or a fallback that
  differs from every installed one in anything it executes or downloads, that
  is everything except `ref` and the asset `sha256` values: type, repo, dest,
  bin, the whole `run` argv, requires, replaces and every asset's os, arch,
  goarm, un-rendered URL template and member (compared as a JSON encoding, so
  argv boundaries are unambiguous). A fallback is a command, not hook text, so
  a changed build command or download host needs a new approval. If the
  installed manifest cannot be read back intact every fallback counts as new.
  Because `ref` may change without a new approval, it must not be able to steer
  a path: manifest validation (`module.ValidFallbackRef`, for built-in and user
  modules alike) accepts only `[0-9A-Za-z][0-9A-Za-z._+/-]*`, at most 128
  characters, with no `..` and no empty or `.` segment; anything else (`../x`,
  `a//b`, `-x`, spaces, `:`, `@`, `?`, `#`, `%`) makes the manifest invalid.
  The ref must also name a real tag or branch, so install and update fetch the
  same state: a ref starting with `refs/`, `pull/`, `merge-requests/` or
  `changes/` and any hexadecimal object id (7 to 64 digits, so `2024` stays a
  valid tag) is rejected. `UpdateGitFallback` resolves the ref with
  `fetch refs/tags/<ref>` and, only when the remote reports "couldn't find
  remote ref", `refs/heads/<ref>` (no `ls-remote`, one git call for a tag; any
  other tag-fetch error, such as a network failure, is returned without trying
  the branch). `git clone --branch` checks branches first, so a name that is
  both a tag and a branch resolves to the branch on install and to the tag on
  update: do not give a tag and a branch the same name.
  The check is shared, so `type = "release"` fallbacks follow it too
  (`release.go` is untouched). A lockfile that recorded a now-invalid
  `fallback_ref` needs no migration: lockfiles are not validated, and a
  malformed user module is only skipped and reported. As
  a second guard `registry update` treats a fallback with an invalid ref as new. Only new ones trigger a second, separate
  question; `--allow-hooks` answers it in advance (and approves a module that
  was installed without approval). `--yes` never grants it: the module is updated
  with `allow_hooks = false` and the output says how to approve it. Declining the
  second question does the same. Changed content of an already approved hook is
  shown in the diff and covered by the normal confirmation; the approval is a
  speed bump, not a sandbox. The new folder is swapped in with
  `modarchive.Install` after `.registry.toml` was written into the temp folder.
  `apply` is unchanged: `internal/engine` has no dependency on `internal/registry`
  or `internal/modarchive` (a test enforces it), so it cannot fetch anything.
- **Offline behaviour:** only `registry install` and `registry update` use the
  network. `apply`, `doctor` and the other commands read the local copy, so
  built-in and local modules behave as before without a network.
- **Updates:** explicit only (`registry update <id>`); never during `apply`.
- **Out of scope:** operating a public registry, ratings, search.

Suggested build order: signature, index and checksum verification as a
standalone package, including the sequence state file; safe archive extraction;
`registry install` with the preview, writing a user module with
`.registry.toml` (done); the hooks gate (done) and `doctor` check; `registry
update`.

## Deferred ideas

Not planned, not tracked in the issue tracker yet.

| Idea | Sketch |
|:--|:--|
| **fish support** | Touches `rcfile`, `initfile` and `platform/shells.go`; needs a `fish.tmpl` per module; `~/.config/fish/config.fish` uses different marker and comment syntax. |
| **Profiles** | A `--profile` flag plus a namespaced `config.toml` section; touches `config` and `ComputePlan`. |
| **Presets / bundles** | Named groups of modules enabled together; a larger change to the config model. |
| **`keychain` (ssh-agent) module** | Not selected so far. |
