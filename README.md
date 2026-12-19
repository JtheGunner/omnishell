<div align="center">

<img src="docs/assets/logo/omnishell-logo-glyph.svg" alt="omnishell logo: a hexagon of six module segments around an amber shell prompt" width="112" height="112">

# omnishell

**Modular, declarative, reversible terminal configuration for macOS and Linux.**
One `config.toml` lists the modules you want; `omnishell apply` installs, renders and wires them into a single tool-managed init file.

<code>📝 config.toml</code> &nbsp;→&nbsp; <code>⚙️ omnishell apply</code> &nbsp;→&nbsp; <code>🐚 init.zsh · init.bash</code>

![License](https://img.shields.io/badge/license-MIT-22c55e?style=flat-square)
![Go](https://img.shields.io/badge/built%20with-Go-00add8?style=flat-square&logo=go&logoColor=white)
![Platforms](https://img.shields.io/badge/macOS%20·%20Linux-supported-0ea5e9?style=flat-square)
![Shells](https://img.shields.io/badge/shells-zsh%20·%20bash-8b5cf6?style=flat-square)
![Dependencies](https://img.shields.io/badge/runtime%20deps-none-f59e0b?style=flat-square)

<a href="https://www.producthunt.com/products/omnishell?embed=true&amp;utm_source=badge-featured&amp;utm_medium=badge&amp;utm_campaign=badge-omnishell" target="_blank" rel="noopener noreferrer"><img alt="omnishell - Modular, declarative, reversible terminal configuration | Product Hunt" width="250" height="54" src="https://api.producthunt.com/widgets/embed-image/v1/featured.svg?post_id=1334552&amp;theme=light&amp;t=1795870899595"></a>

<img src="docs/assets/demo/omnishell-demo.svg" alt="Animated terminal demo: omnishell init creates the config and hooks it into bash, omnishell enable fzf enables the fzf module, omnishell apply shows its plan and installs fzf after the answer y, and exec $SHELL opens the new shell" width="800">

</div>

---

## 🎯 What it is

`omnishell` is a single static binary that applies **terminal configuration** on
macOS and Linux in a **modular, declarative, reversible** way. You keep a plain
local file — `config.toml` — that lists which *modules* are enabled and their
options. Running `omnishell apply` then:

1. installs any programs a module needs (via the detected system package
   manager — `brew`, `apt`, `dnf`, `pacman`, `zypper`, `apk` — with a `git`
   clone fallback, pinned to a release tag, when the manager has no package
   for the module or its repositories cannot provide it),
2. renders each module's shell snippet,
3. writes everything into a single tool-managed init file per shell (`init.zsh` / `init.bash`), sourced from your `~/.zshrc` / `~/.bashrc` via
   one marker block,
4. records the result in a lockfile for idempotency, drift detection and clean
   removal.

> [!NOTE]
> Your own `.zshrc` / `.bashrc` is never rewritten beyond that one marker block,
> every write is backed up first, and running `apply` twice with no config change
> is a no-op. No git repo, no account, and no network are required for normal use.

---

## 📦 Install

Homebrew:

```sh
brew install jthegunner/tap/omnishell
```

Curl (servers without Homebrew — downloads the matching binary):

```sh
curl -fsSL https://raw.githubusercontent.com/JtheGunner/omnishell/main/install.sh | sh
```

The installer resolves the latest release through the `github.com` redirect, so
it does not use the rate-limited GitHub API. To install a specific release, set
`OMNISHELL_VERSION` (for example `OMNISHELL_VERSION=v0.5.0`).

To update an installation that did not come from Homebrew, run
`omnishell self-update` (`--check` only reports whether a newer release exists).
Homebrew installs update with `brew upgrade jthegunner/tap/omnishell`.

Go:

```sh
go install github.com/JtheGunner/omnishell/cmd/omnishell@latest
```

### 🖥️ Supported platforms

| | OS | Architecture | `uname -m` | Release archive |
|-|----|--------------|------------|-----------------|
| 🍎 | macOS | x86_64, arm64 | `x86_64`, `arm64` | `omnishell_darwin_amd64`, `omnishell_darwin_arm64` |
| 🐧 | Linux | x86_64 | `x86_64` | `omnishell_linux_amd64` |
| 🐧 | Linux | arm64 | `aarch64` | `omnishell_linux_arm64` |
| 🐧 | Linux | armv7 (also a 32-bit userland on a 64-bit CPU) | `armv7l`, `armv8l` | `omnishell_linux_armv7` |
| 🐧 | Linux | armv6 (Raspberry Pi 1 / Zero) | `armv6l` | `omnishell_linux_armv6` |

On 32-bit ARM, `starship` installs a release binary on armv6 and armv7, and `mise`, `tealdeer` and `navi` on armv7. `broot` has no 32-bit ARM binary, so it builds from source there (needs Rust).

---

## 🚀 Quick start

```sh
omnishell init                 # create the config, hook it into your shells
omnishell enable fzf           # or edit ~/.config/omnishell/config.toml by hand
omnishell apply                # install packages + write the init files
exec $SHELL                    # open a new shell to pick up the changes
```

`omnishell init` creates `~/.config/omnishell/config.toml` with everything
disabled and inserts the `source` marker block into the detected shells' rc
files. `enable` / `disable` / `set` only edit `config.toml` — nothing touches
your system until you run `omnishell apply`.

---

## 🎛️ Commands

`-h` / `--help` works on every command.

| Command                                | Purpose                                                                                                                                                                                                                                                                                                    | Flags                                                                                                                                                                                                                                                                                                           |
|----------------------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `omnishell init`                       | Create the omnishell config and hook it into your shells. Idempotent.                                                                                                                                                                                                                                      | —                                                                                                                                                                                                                                                                                                               |
| `omnishell list`                       | List known modules and their status (enabled/disabled, packages, platforms, shells, source, description).                                                                                                                                                                                                  | `--json` (emit a JSON array instead of the table; also includes each module's `homepage`)                                                                                                                                                                                                                       |
| `omnishell cheatsheet [id ...]`        | Print the commands, aliases and key bindings your active modules provide, as Markdown (read-only; see below).                                                                                                                                                                                              | `--shell zsh\|bash` (default: `$SHELL` if managed, else the first managed shell)                                                                                                                                                                                                                                |
| `omnishell tui`                        | Browse and toggle modules in a full-screen terminal UI: a module list with description, homepage, package status, platforms and shells, a `/` filter, and Space to enable or disable the selected module (written to `config.toml` at once, like `enable` / `disable`). `o` edits the module's options (bool, enum, string and int; each change is written at once and validated like `omnishell set`). `a` previews the plan; confirming it closes the UI and runs `omnishell apply`, which still asks before it changes anything. Modules that cannot run on this host are dimmed with the reason; a module that only lacks OS support can still be enabled, but `apply` skips it. Needs an interactive terminal (exit 2 otherwise).                                                                                          | —                                                                                                                                                                                                                                                                                                               |
| `omnishell enable <module>`            | Enable a module in the config. Does not apply.                                                                                                                                                                                                                                                             | —                                                                                                                                                                                                                                                                                                               |
| `omnishell disable <module>`           | Disable a module in the config. Does not apply.                                                                                                                                                                                                                                                            | —                                                                                                                                                                                                                                                                                                               |
| `omnishell set <module>.<key> <value>` | Set a module option in the config, validated against that module's option schema.                                                                                                                                                                                                                          | —                                                                                                                                                                                                                                                                                                               |
| `omnishell config sync`                | After an upgrade, compare `config.toml` with the installed modules: lists the options a module gained (with default and description) and the options and module tables that no longer exist. Without `--write` it only shows that diff. With `--write` it first backs the file up (an `omnishell rollback` snapshot), adds new options as commented-out lines holding their default, and removes the stale entries; your comments, values and the order of the file are kept. Only modules that already have a `[modules.<id>]` table are looked at. Anything it cannot edit safely (inline tables, dotted keys) is reported for you to change by hand.| `--write`                                                                                                                                                                                                                                                                                                       |
| `omnishell validate`                   | Check `config.toml` against the module option schemas and dependency rules (`requires` / `conflicts` / cycles). Computes no plan and probes nothing on the host; exit 2 on any problem. Useful in CI for a version-controlled `config.toml`.                                                               | `--json` (emit a JSON object instead of the text report)                                                                                                                                                                                                                                                        |
| `omnishell apply`                      | Bring your shells up to date with the config.                                                                                                                                                                                                                                                              | `--dry-run` (show the plan without changing anything), `--force` (overwrite init files that were edited by hand), `--no-packages` (skip package installation), `-y` / `--yes` (apply without the confirmation prompt), `--reload` (re-exec `$SHELL` after a successful apply; no-op in a non-interactive shell) |
| `omnishell diff`                       | Show what apply would change (`apply --dry-run`).                                                                                                                                                                                                                                                          | —                                                                                                                                                                                                                                                                                                               |
| `omnishell doctor`                     | Check the installed shell environment for drift. Exit 3 if any drift is found. `--fix` repairs the drift a re-apply resolves (missing / stale init file, missing rc source line, orphaned lockfile entries); a hand-edited init file and missing packages are left for a manual `apply` / `apply --force`. | `--fix` (repair re-apply-able drift), `-y` / `--yes` (with `--fix`, skip the prompt)                                                                                                                                                                                                                            |
| `omnishell bench`                      | Measure how much sourcing the generated `init.<shell>` adds to shell startup, per managed shell, and warn when it exceeds the startup budget. A rough guide (moves with machine load), always exits 0.                                                                                                     | `--json` (emit a JSON object), `--runs <n>` (timed runs per measurement, default 5)                                                                                                                                                                                                                             |
| `omnishell rollback`                   | List backup snapshots, or restore files/lockfile to their state before a chosen one (`--to <timestamp>`), undoing that run and everything after it. Never touches packages; `config.toml` only when you roll back an `omnishell config sync` snapshot.                                                                                                               | `--to <timestamp>`, `--dry-run`, `-y` / `--yes`                                                                                                                                                                                                                                                                 |
| `omnishell remove <id>`                | Disable a module and drop its shell section, then re-apply.                                                                                                                                                                                                                                                | `--dry-run`, `--purge` (also uninstall the module's packages, run its remove hook, and delete vendored files), `-y` / `--yes`                                                                                                                                                                                   |
| `omnishell uninstall`                  | Remove omnishell's shell integration (marker block + generated `init.<shell>` files). Every touched file is backed up first.                                                                                                                                                                               | `--purge` (also delete `~/.config/omnishell` entirely), `-y` / `--yes`                                                                                                                                                                                                                                          |
| `omnishell self-update` | Update the binary to the latest release, for hosts without Homebrew: resolves the newest tag through the `github.com` redirect (like `install.sh`), verifies the archive against `checksums.txt` (SHA-256), then atomically replaces the running binary. Only a strictly newer release updates; on any failure the old binary stays. On a Homebrew install it points to `brew upgrade jthegunner/tap/omnishell` instead. It never uses sudo, and a development build is never replaced. | `--check` (only report whether a newer release exists) |
| `omnishell version`                    | Print the omnishell version.                                                                                                                                                                                                                                                                               | —                                                                                                                                                                                                                                                                                                               |
| `omnishell completion`                 | Cobra-generated shell autocompletion script generator (distinct from the `completion` module).                                                                                                                                                                                                             | —                                                                                                                                                                                                                                                                                                               |

`omnishell cheatsheet` is a quick reminder of what your enabled modules gave
you, without opening the README. Example with a module `direnv` that ships a
`cheatsheet.tmpl`. Modules without one are listed at the end, and a module whose
packages are not installed yet is flagged. A module id that is not active exits
2; a template that fails to render is reported on stderr and exits 1.

```text
$ omnishell cheatsheet
# omnishell cheatsheet (zsh)

## direnv (direnv)
Per-directory environment variables

- `direnv allow` — trust the `.envrc` in the current directory
- `direnv deny` — revoke that trust
```

---

## 📖 Shell completion & man page for the `omnishell` command

Not to be confused with the `completion` **module** (which configures *your
shell's* completion system) — this is tab-completion for typing `omnishell`
itself, plus `man omnishell`.

- **Homebrew** installs the bash/zsh completions and the man pages automatically.
- **`install.sh`** drops them into `$XDG_DATA_HOME` (`~/.local/share`) on a
  best-effort basis — bash into `bash-completion/completions/`, zsh into
  `zsh/site-functions/` (make sure that dir is on your `$fpath`), man into
  `man/man1/`.
- **`go install`**: generate on demand, e.g.
  `omnishell completion zsh > ~/.local/share/zsh/site-functions/_omnishell`.

---

## 🔧 How it works

The config directory is `$XDG_CONFIG_HOME/omnishell`, or `~/.config/omnishell`
when `XDG_CONFIG_HOME` is unset:

|    | Path                     | What it is                                                                                                                                                                                                   |
|:--:|--------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| 📝 | `config.toml`            | The file you edit (by hand, or via `enable` / `disable` / `set`). The `[omnishell]` table also takes `startup_budget_ms` (default `200`) — the per-shell added-cost threshold `omnishell bench` warns above. |
| 🐚 | `init.zsh` / `init.bash` | Tool-generated. **Do not edit** — `apply` regenerates them and `doctor` flags manual edits.                                                                                                                  |
| 🔒 | `state.lock.json`        | Machine-managed lockfile (idempotency, drift detection, clean removal). Not for editing.                                                                                                                     |
| 🛰️ | `registry-state.json`    | Machine-managed: the last index `sequence` seen per registry URL (replay protection). Never part of a backup, so `rollback` leaves it alone. Not for editing. |
| 💾 | `backups/<timestamp>/`   | Every rc-file and init-file write is copied here first.                                                                                                                                                      |
| 🧩 | `modules/<id>/`          | Your own modules (same format as the built-ins).                                                                                                                                                             |
| 📥 | `vendor/`                | Clones made by the `git` package fallback (`apply` moves them to the tag the manifest pins and rebuilds) and `bin/` with release binaries. The init files append `vendor/bin` to `PATH`.                                                                                                     |

### 🛰️ Registries (`[registries]`)

`config.toml` can pin remote module registries. There is no default registry;
trust comes only from what you list here:

```toml
[registries.team]
url  = "https://modules.example.com/omnishell"   # https only, no credentials
keys = ["<base64 Ed25519 public key>"]           # one or more, 32 bytes each
```

An invalid URL (not HTTPS, credentials, duplicate) or key (not standard base64
of 32 bytes) is a config error (exit 2). A registry's `index.toml` is only
used when `index.toml.sig` verifies against one of the pinned keys, the index
has not expired, its `sequence` is not lower than the last one seen, and its
module ids and archive paths are valid. `omnishell config sync` leaves the
`[registries]` tables untouched. Operators publishing a registry: see
[docs/registry-signing.md](docs/registry-signing.md).

#### Installing a module: `omnishell registry install <id>`

```sh
omnishell registry install greeter                  # preview, then asks [y/N]
omnishell registry install greeter --allow-hooks    # also let hooks/fallbacks run
```

The command verifies the index and the archive checksum, then prints what would
land on your system: packages, fallbacks, hooks and the **full text of every
file**. Control characters, invisible Unicode and invalid UTF-8 are shown as
escapes (`\x1b`, `\u202e`) with a warning and a count per file. After you
confirm, the module sits in `modules/<id>/` with a `.registry.toml` and is
enabled like any user module (`omnishell enable <id>`, `omnishell apply`).

| Flag | Meaning |
|------|---------|
| `--registry <name-or-url>` | Pick the registry when several offer the id (otherwise the command stops and lists them) |
| `--version <v>` | Install this version instead of the newest |
| `--allow-hooks` | Let the module's hooks and fallbacks run. **This is no sandbox**: they run with your privileges. Without it they are installed but skipped. |
| `--override` | Allow replacing a built-in module with the same id |
| `--allow-downgrade` | Allow an older version than the installed one |
| `-y`, `--yes` | Skip the confirmation only; the preview is still printed and none of the flags above is implied. Without `--yes` a terminal is required. |

A hand-written local module with the same id is never overwritten, and a
signature or checksum error leaves existing module folders unchanged.
Remaining risks: the module's shell snippets run in every new shell, so the
preview is only as good as your reading of it; there is no command to remove a
registry module yet (run `omnishell disable <id>`, `omnishell apply`, then
delete `modules/<id>/`).

#### Updating a module: `omnishell registry update <id>`

```sh
omnishell registry update greeter                   # diff, then asks [y/N]
omnishell registry update greeter --allow-hooks     # also approve new hooks/fallbacks
```

Looks in the registry the module was installed from (the URL in its
`.registry.toml`; an update never switches source) for a strictly newer
version. Without one it prints "up to date" and changes nothing; an older or
not comparable version is never installed (going back is `registry install
<id> --version <v> --allow-downgrade`). Before you confirm it prints the
packages, fallbacks and hooks of the new version and a diff of every file
against the installed version, with the same visible escapes as `install`.
Only a folder with a matching `.registry.toml` is replaced.

| Flag | Meaning |
|------|---------|
| `--registry <name-or-url>` | Only narrows the registries at the recorded URL; it cannot point an update at another source |
| `--allow-hooks` | Approve the module's hooks and fallbacks, including new ones. **No sandbox.** |
| `--discard-local-changes` | Replace the folder although its files differ from the install record (changed, missing or additional files). Without it the command lists them and stops. `--yes` never implies it. |
| `-y`, `--yes` | Skip the update confirmation only. Without `--yes` a terminal is required. |

The stored hook approval is kept. If the new version brings a hook file or a
fallback the installed one did not have (for a fallback: any change to what it
executes or downloads, everything except `ref` and `sha256`), you are asked a
second question; with
`--yes` the module is updated with hooks and fallbacks switched off
(`allow_hooks = false`) and the output says how to approve them. Changed
content of an already approved hook appears in the diff and is covered by the
normal confirmation: the approval is a speed bump, not a sandbox. The diff is
against the installed files as recorded; a file you edited locally has no
recorded content (only its hash), so it is shown in full instead. `omnishell
apply` never updates a registry module and never uses the network for it.

Each managed rc file gets **exactly one** marker block, appended at the end:

```sh
# >>> omnishell >>>
[[ -f "$HOME/.config/omnishell/init.zsh" ]] && source "$HOME/.config/omnishell/init.zsh"
# <<< omnishell <<<
```

The generated `init.<shell>` file carries a header with a `Content hash`, then
one section per module wrapped in
`# >>> omnishell:<id> (v<ver>) >>>` … `# <<< omnishell:<id> <<<` markers, in
dependency order. It is written atomically (temp file + rename) after the old
copy is backed up. Only `apply`, `remove`, and `uninstall` change your system (and `init` inserts the rc block); everything else just reads or edits
`config.toml`.

---

## 🧩 Built-in modules

| id                    | Description                                                                                                                                                                                                                                                                                                                                                                                                 | Packages                                                                                | Shells    | Options                                                                                                                                   |
|-----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|-----------------------------------------------------------------------------------------|-----------|-------------------------------------------------------------------------------------------------------------------------------------------|
| `completion`          | Enable shell completion with case-insensitive matching. For bash it also sources `bash-completion` (Homebrew path first, then the distro paths; needs Bash 4.2+, so the macOS system Bash 3.2 is skipped). The package is installed on zsh-only hosts too, though only the bash snippet uses it | `bash-completion` (`bash-completion@2` on Homebrew)                                     | zsh, bash | —                                                                                                                                         |
| `zsh-completions`     | Extra zsh completion definitions, put on `fpath` before `compinit` runs (zsh) — [zsh-users/zsh-completions](https://github.com/zsh-users/zsh-completions). `omnishell doctor` warns when its directory (or the parent) is writable by group or others, which makes `compinit` report "insecure directories"                                                                                                 | `zsh-completions`; `git` fallback                                                       | zsh       | —                                                                                                                                         |
| `dynamic-completion`  | Bash completion for CLIs that complete themselves, through bash's native `complete -C <binary> <name>` (no static completion scripts). `commands` lists what to register: `name` (for example `terraform`, `vault`) or `name=binary` for tools with a separate completer (`aws=aws_completer`). Only binaries found on `PATH` when the shell starts are registered; missing ones are skipped silently. Installs nothing: the binaries themselves come from you or another module. **Bash only by decision:** zsh gets completion through `completion` and `zsh-completions`; `bashcompinit` is deliberately not used. | — (config only) | bash | `commands` (`list<string>`, default empty) |
| `history`             | Larger, de-duplicated, shared shell history and prefix search                                                                                                                                                                                                                                                                                                                                               | — (config only)                                                                         | zsh, bash | `size` (int, default `50000`)                                                                                                             |
| `autosuggestions`     | Fish-style grey inline command suggestions from history (zsh) — [zsh-users/zsh-autosuggestions](https://github.com/zsh-users/zsh-autosuggestions)                                                                                                                                                                                                                                                           | `zsh-autosuggestions`; `git` fallback                                                   | zsh       | `highlight_style` (string, default `fg=8`)                                                                                                |
| `syntax-highlighting` | Colour commands green/red as you type depending on validity (zsh) — [zsh-users/zsh-syntax-highlighting](https://github.com/zsh-users/zsh-syntax-highlighting)                                                                                                                                                                                                                                               | `zsh-syntax-highlighting`; `git` fallback                                               | zsh       | —                                                                                                                                         |
| `you-should-use`      | Reminds you of an existing alias when you type the long command it stands for (`git status` → `gs`) — [MichaelAquilina/zsh-you-should-use](https://github.com/MichaelAquilina/zsh-you-should-use). Loads after `modern-aliases`, so its aliases count. The plugin is GPL-3.0; omnishell only installs and sources it. Hardcore mode (refusing commands) is deliberately not offered | `zsh-you-should-use` (Homebrew); every other manager uses the pinned `git` fallback | zsh | `message_position` (`enum` `before` \| `after`, default `before`), `mode` (`enum` `BESTMATCH` \| `ALL`, default `BESTMATCH`), `ignored_aliases` (`list<string>`, default empty) |
| `fzf`                 | Ctrl+R history search as a fuzzy, scrollable list (+ optional Ctrl+T) — [junegunn/fzf](https://github.com/junegunn/fzf)                                                                                                                                                                                                                                                                                     | `fzf`; `git` fallback                                                                   | zsh, bash | `ctrl_r` (bool, default `true`), `ctrl_t` (bool, default `false`), `default_opts` (string, default `--height 40% --reverse --border`)     |
| `zoxide`              | Smarter cd that learns your most-used directories — [ajeetdsouza/zoxide](https://github.com/ajeetdsouza/zoxide)                                                                                                                                                                                                                                                                                             | `zoxide`                                                                                | zsh, bash | `cmd` (string, default `z`)                                                                                                               |
| `direnv`              | Per-directory environment variables loaded from `.envrc` files (each new `.envrc` needs a one-time `direnv allow`) — [direnv/direnv](https://github.com/direnv/direnv)                                                                                                                                                                                                                                      | `direnv`; `git` fallback                                                                | zsh, bash | `log_format` (string, default `""` = silent), `whitelist` (`list<string>`, default `[]`)                                                  |
| `mise`                | Per-project runtime versions (node, python, go, …) from `mise.toml` / `.tool-versions` — [jdx/mise](https://github.com/jdx/mise)                                                                                                                                                                                                                                                                            | `mise` (`brew`, `pacman`); else release binary, then `git` + `cargo` fallback                   | zsh, bash | `mode` (`enum` `activate` \| `shims`, default `activate`)                                                                                 |
| `pay-respects`        | Suggest a corrected command after a failed one, run via the alias (a Rust `thefuck` alternative) — [iffse/pay-respects](https://github.com/iffse/pay-respects)                                                                                                                                                                                                                                              | `pay-respects` (`brew`); else `git` + `cargo` fallback (needs Rust)                     | zsh, bash | `alias` (string, default `f`)                                                                                                             |
| `atuin`               | SQLite-backed shell history with fuzzy search, context and stats — [atuinsh/atuin](https://github.com/atuinsh/atuin). **Mutually exclusive with `fzf`** (both bind Ctrl+R) — enabling both is a config error.                                                                                                                                                                                               | `atuin` (`brew`, `pacman`); else `git` + `cargo` fallback (needs Rust)                  | zsh, bash | `bind_ctrl_r` (bool, default `true`), `bind_up_arrow` (bool, default `true`)                                                              |
| `ble-sh`              | Autosuggestions and syntax highlighting for **bash** (until now zsh-only) via [ble.sh](https://github.com/akinomyoga/ble.sh). **Opt-in, bash only: it replaces parts of Readline** with its own line editor, so it **conflicts with `fzf` and `atuin`** (they rebind Ctrl+R and the completion keys; enabling either alongside is a config error) and may interact with your own `bind` settings. Loads after `completion` and `history`; sourced with `--attach=prompt` in interactive shells only. Built from a pinned clone (`v0.4.0-devel3`), so it needs `make`, `gawk` and `git` (on macOS: `brew install gawk`). A missing build is skipped silently. | pinned `git` clone built with `make` (no package manager ships it) | bash | — |
| `zsh-edit-select`     | Edit the command line like a text editor: Shift+arrow selection, copy, cut, paste, undo/redo, type-to-replace and mouse selections — [Michael-Matta1/zsh-edit-select](https://github.com/Michael-Matta1/zsh-edit-select) (MIT), installed from the [JtheGunner fork](https://github.com/JtheGunner/zsh-edit-select) whose installer can configure terminals. **It needs terminal key bindings** that send its key sequences to the shell: switch on the terminals you use with the `terminal_*` options and `apply` runs the plugin's own installer for them (restart the terminal afterwards). On macOS it also needs Accessibility permission for mouse selections (`edit-select setup-ax`). Those terminal files are written by the plugin's installer, not by omnishell, so backups, `rollback` and `doctor` do not cover them. Loads after `completion`, `autosuggestions` and `syntax-highlighting`. **A manual install blocks it**: remove the plugin's `source` line from `~/.zshrc`, delete the old clone and stop its agent. `omnishell cheatsheet` lists the keys | pinned `git` clone of the fork (`v0.7.02`); on macOS `apply` builds the clipboard agent with `make` (Xcode Command Line Tools). **On Linux the plugin itself downloads its agent on the first shell start, from its latest GitHub release rather than the pinned tag** (checked against that release's `SHA256SUMS.txt`, not against anything omnishell pins); `edit-select build` compiles it from source instead | zsh | `terminal_ghostty`, `terminal_kitty`, `terminal_alacritty`, `terminal_wezterm`, `terminal_foot`, `terminal_konsole`, `terminal_iterm2`, `terminal_vscode`, `terminal_windows_terminal` (bool, default `false`) |
| `modern-aliases`      | Replace ls/cat/find with [eza](https://github.com/eza-community/eza), [bat](https://github.com/sharkdp/bat) and [fd](https://github.com/sharkdp/fd) when selected                                                                                                                                                                                                                                           | `eza`, `bat`, `fd`; `eza` as a release binary where the manager has no package        | zsh, bash | `replace` (`list<enum>` of `ls`, `cat`, `find`; default `["ls", "cat", "find"]`)                                                          |
| `colorized-man`       | Syntax-highlighted man pages via [bat](https://github.com/sharkdp/bat) when present, with a zero-dependency `less` colour fallback                                                                                                                                                                                                                                                                          | — (config only)                                                                         | zsh, bash | —                                                                                                                                         |
| `tealdeer`            | A fast `tldr` client: short, practical command examples instead of long man pages — [tealdeer-rs/tealdeer](https://github.com/tealdeer-rs/tealdeer). The page cache is not filled by `apply`; `tldr` downloads it on first use                                                                                                                                                                              | `tealdeer` (all managers); else a verified release binary (Linux x86_64, arm64, armv7)  | zsh, bash | —                                                                                                                                         |
| `navi`                | Interactive cheatsheet browser: pick a command from your cheatsheets and fill in its arguments — [denisidoro/navi](https://github.com/denisidoro/navi). Requires `fzf` (its selector). The widget opens on **Ctrl+G**, which `fzf` and `atuin` leave free; no cheatsheets are shipped | `navi` (all managers); else a verified release binary (Linux x86_64, arm64, armv7) | zsh, bash | `key` (`ctrl-<letter>` or `alt-<letter>`, default `ctrl-g`; Ctrl+G is restored to its shell default when changed; bash older than 4.0 keeps Ctrl+G) |
| `ls-colors`           | A consistent, readable colour palette for `ls` / `eza` and filename completion (`LS_COLORS` on Linux, `LSCOLORS` on macOS)                                                                                                                                                                                                                                                                                  | — (config only)                                                                         | zsh, bash | —                                                                                                                                         |
| `root-loops`          | Recolour the terminal to a [rootloops.sh](https://rootloops.sh)-generated 16-colour palette on shell start via OSC 4/10/11 escapes (tmux-aware). **Opt-in: it overrides your terminal's own colours.** `auto` follows the system light/dark setting (`AppleInterfaceStyle` on macOS, the freedesktop `color-scheme` portal on Linux).                                                                       | — (config only)                                                                         | zsh, bash | `appearance` (`enum` `auto` \| `dark` \| `light`, default `auto`)                                                                         |
| `delta`               | Syntax-highlighted `git` diffs: [delta](https://github.com/dandavison/delta) becomes git's pager through `GIT_PAGER`. `~/.gitconfig` is never edited (omnishell writes no files outside its init files), so `interactive.diffFilter` is not set and an existing `GIT_PAGER` is kept. Loads after `pager-defaults` | `git-delta` (`brew`, `apt`, `dnf`, `pacman`, `zypper`), `delta` (`apk`); no release fallback | zsh, bash | `side_by_side` (bool, default `false`), `navigate` (bool, default `true`), `line_numbers` (bool, default `true`) |
| `pager-defaults`      | Sensible `less` defaults: colour passthrough, quit-if-one-screen, smart-case search, a saved search history                                                                                                                                                                                                                                                                                                 | — (config only)                                                                         | zsh, bash | —                                                                                                                                         |
| `window-title`        | Keep the terminal window/tab title set to the current working directory                                                                                                                                                                                                                                                                                                                                     | — (config only)                                                                         | zsh, bash | —                                                                                                                                         |
| `spell-correction`    | zsh's built-in spelling correction: offers to fix a mistyped command name (`gti` → `git`). **Opt-in: it asks `zsh: correct 'x' to 'y' [nyae]?` on unknown commands, which interrupts typing for some users.** `scope = "all"` also checks arguments, including file names that do not exist yet (`mkdir foo`) — noisier. `nocorrect_commands` lists commands to exempt from correction (`git`, `mkdir`, …): each becomes a `nocorrect` alias, and a command another module already aliases is left alone.                                                                                    | — (config only)                                                                           | zsh       | `scope` (`enum` `commands` \| `all`, default `commands`), `nocorrect_commands` (`list<string>`, default empty)                                                                                    |
| `fzf-tab`             | Replace the zsh completion menu with a scrollable, previewable fzf picker (`cd <Tab>`, `git checkout <Tab>`, …) — [Aloxaf/fzf-tab](https://github.com/Aloxaf/fzf-tab). Requires `fzf`.                                                                                                                                                                                                                      | `git` clone (no distro package)                                                         | zsh       | `cd_preview` (bool, default `true`)                                                                                                       |
| `omnishell-prompt`    | A small, fast, git-aware two-line prompt with no external dependency. **Opt-in: it sets `PROMPT` / `PS1`** — leave it off if you already run a prompt framework (starship, powerlevel10k, …).                                                                                                                                                                                                               | — (config only)                                                                         | zsh, bash | `style` (`enum` `minimal` \| `full`, default `minimal`), `show_duration` (bool, default `false`; zsh only), `char` (string, default `❯`) |
| `starship`            | The minimal, blazing-fast cross-shell prompt — [starship.rs](https://starship.rs). **Opt-in: it sets the prompt.** Seeds `~/.config/omnishell/starship.toml` (a curated single-line theme) the first time a shell starts and points `STARSHIP_CONFIG` at it — edit that file to taste, omnishell never overwrites it. **Mutually exclusive with `omnishell-prompt`** — enabling both is a config error.     | `starship` (`brew`, `apt`, `pacman`, `apk`); else release binary, then `git` + `cargo` fallback | zsh, bash | —                                                                                                                                         |
| `broot`               | A navigable directory-tree TUI; the `br` function cd's into the directory you pick — [Canop/broot](https://github.com/Canop/broot)                                                                                                                                                                                                                                                                          | `broot` (`brew`, `apt`, `dnf`, `pacman`); else release binary, then `git` + `cargo` fallback    | zsh, bash | `cmd` (string, default `br`)                                                                                                              |
| `welcome`             | Run [fastfetch](https://github.com/fastfetch-cli/fastfetch) on every interactive shell start for a system summary. **Opt-in — this runs a program on each new shell and adds visible startup latency.**                                                                                                                                                                                                     | `fastfetch`; `git` + `cmake` fallback                                                   | zsh, bash | `only_ssh` (bool, default `false`)                                                                                                        |
| `tmux`                | Auto-attach to (or start) a [tmux](https://github.com/tmux/tmux) session on interactive shell start, unless already inside one (`$TMUX` set). **Opt-in — every new interactive shell drops you into the multiplexer.** Loads before the prompt modules so the session is up before the prompt initialises. Set `auto_attach = false` to only manage the `tmux` package and emit nothing into shell startup. | `tmux` (all managers)                                                                   | zsh, bash | `session` (string, default `default`), `auto_attach` (bool, default `true`)                                                               |
| `dutix`               | Manage the default apps for file extensions, UTIs and URL schemes from the command line — [jackchuka/dutix](https://github.com/jackchuka/dutix) (MIT). **macOS only** (12 Monterey or newer; not checked); on Linux `apply` skips it. Adds tab completion for `dutix`, which needs the `completion` module (and Bash 4.2+ in bash). omnishell never changes a default app itself. **Opt-in: installed from the author's third-party tap `jackchuka/tap`, version not pinned** | `jackchuka/tap/dutix` (Homebrew only; without Homebrew the module is degraded) | zsh, bash | — |

`zsh-completions`, when enabled, loads before `completion` so its directory is on `fpath` when `compinit` runs.
`dutix` (macOS) loads after `completion`, because its tab completion needs the completion system to be running.
`dynamic-completion` (bash) loads after `completion`. `ble-sh` (bash) loads after `completion` and `history`, and cannot be enabled together with `fzf` or `atuin`.
`you-should-use` loads after `modern-aliases`. `autosuggestions` and `syntax-highlighting` are zsh-only and render after every other module except `zsh-edit-select` (with `syntax-highlighting` after `autosuggestions`); `fzf-tab`, when enabled,
loads after `completion`/`fzf` and before both of those. `zsh-edit-select` loads after both, the order the plugin is written for. `tmux`, when enabled,
loads before the prompt modules (`starship`, `omnishell-prompt`).

### 🔨 Build prerequisites for the `git` fallback

> [!NOTE]
> `mise`, `starship` and `broot` install a verified release binary first (Linux x86_64 and arm64; on 32-bit ARM `starship`, and `mise` on armv7). The prerequisites below only apply to them on other architectures.

When no package is available, some modules are built from source. Before
cloning anything, `omnishell apply` checks that the required tools are present
(`<tool> --version`) and, if a minimum applies, recent enough. If something is
missing, the module is reported as degraded with a message such as
`fallback prerequisites missing: cargo >= 1.95 (found 1.75.0); cmake (not found)`.
omnishell does not install build tools — install them yourself and re-run
`omnishell apply`.

| 🧱 | Module         | Needs                  |
|----|----------------|------------------------|
| 🦀 | `mise`         | `cargo` ≥ 1.95, `cmake` |
| 🦀 | `starship`     | `cargo` ≥ 1.95         |
| 🦀 | `atuin`        | `cargo` ≥ 1.95         |
| 🦀 | `broot`        | `cargo` ≥ 1.85         |
| 🦀 | `pay-respects` | `cargo` ≥ 1.85         |
| ⚙️ | `welcome`      | `cmake`                |
| ⚙️ | `ble-sh`       | `make`, `gawk`, `git`  |
| ⚙️ | `zsh-edit-select` | `git`; on macOS `make` and `clang` (Xcode Command Line Tools) |

> [!TIP]
> Distribution `cargo` packages are often too old. Install a current Rust
> toolchain with [rustup](https://rustup.rs), and `cmake` from your package
> manager. The versions above are the minimums the upstream projects declare
> and can change with new releases.

---

## ✍️ Writing your own module

A module is just a folder: a `manifest.toml`, one `zsh.tmpl` / `bash.tmpl` per
shell, and an optional `hooks/` directory. Drop it in
`~/.config/omnishell/modules/<id>/` and it shows up in `omnishell list` with no
rebuild; a user module with the same id as a built-in overrides it (and
`doctor` flags the shadowing). See
[docs/writing-a-module.md](docs/writing-a-module.md) for the full manifest
reference, the template context, and a worked example.

---

## 🛡️ Safety

- Nothing changes on your system without `omnishell apply`, `omnishell remove`,
  or `omnishell uninstall` (`init` also inserts the rc marker block).
- Every write to a rc file or init file is preceded by a timestamped backup
  under `~/.config/omnishell/backups/<timestamp>/`.
- `apply` refuses to overwrite an `init.<shell>` file that was edited by hand (exit 1); it tells you to re-run with `--force`. `omnishell doctor` reports
  the same condition as `initfile-edited` drift.
- Init files are swapped in atomically only at the very end of `apply`; an
  abort before that leaves the old state intact.
- `omnishell doctor` reports drift (missing packages, hand-edited init files,
  missing `source` line, orphaned lockfile entries, shadowed built-ins) and is
  CI-friendly via exit code 3. It also warns (without failing) about
  group- or world-writable completion directories of the `zsh-completions`
  module and prints the `chmod go-w` command; it never changes permissions
  itself.
- `omnishell doctor` also compares every registry module (a user module with a
  `.registry.toml`) with the per-file SHA-256 hashes and execute bits recorded
  at install time. Changed, missing and additional files and a changed execute
  permission are reported as `registry-module-drift` (exit 3); `doctor --fix`
  does not repair it and points to `omnishell registry install` instead. The
  check is offline and skips local and built-in modules. It catches accidental
  edits and incomplete writes, not an attacker who can also change
  `.registry.toml`.
- `omnishell rollback` restores files and the lockfile from a backup snapshot (see Commands) — but never packages or vendored files, and
  `config.toml` only from a snapshot `omnishell config sync --write` took. The one-time backup `omnishell init` takes of your rc file
  before inserting the marker block is a snapshot like any other: rolling back
  to it removes omnishell's rc integration (like a targeted `uninstall`),
  leaving `config.toml` in place. Two cases stay outside `rollback`: an
  `uninstall --purge` backup (saved outside the config directory since
  `--purge` deletes it — restoring it is manual, the path is printed when it
  runs); and anything `remove --purge` uninstalled (packages, vendored files)
  — `remove --purge` reverses those, not `rollback`.

---

## 🔢 Exit codes

| Code | Meaning                                                                |
|------|------------------------------------------------------------------------|
| 0    | Success                                                                |
| 1    | Application error — e.g. package install failed, or ≥1 module degraded |
| 2    | Config / schema error — nothing was changed                            |
| 3    | Drift detected (`omnishell doctor` only)                               |

---

## 🚧 Not in v1

- fish support
- a registry client beyond `registry install` and `registry update`: removing a registry module, search and ratings; installing modules from an arbitrary URL
- profiles (different module sets per machine)
- Windows / PowerShell

---

## 🤝 Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for build commands, test requirements,
and the module-authoring reference.

---

## 📜 Changelog

See [CHANGELOG.md](CHANGELOG.md) for release history.

---

## 📄 License

MIT — see [LICENSE](LICENSE). © 2026 Jeffry Würmli.

<div align="center">
<sub>One binary, one config file, one init file per shell — and a backup before every write.</sub>
</div>
