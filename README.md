# gh-qw

Spend less time thinking about working directories and more time on development.

gh-qw is a GitHub CLI extension for developers working across repositories and
parallel tasks. It gives repositories and linked Git worktrees predictable
locations, so starting, resuming, and finishing work does not depend on
remembering where each directory was placed.

## Why gh-qw?

- **Prepare a place to work:** clone to a predictable destination or register
  an existing checkout in place with `add`. Use `add --move` to relocate it,
  or `add --worktree` for parallel work.
- **Find the right place again:** list explicitly registered repositories,
  linked worktrees, or both, and pass their paths to other tools.
- **Clean up deliberately:** `forget` unregisters a location without removing
  its files; actual deletion remains separate and explicit.

Git owns branches and worktree registrations; gh owns GitHub network operations
and authentication. gh-qw adds consistent placement, discovery, and cleanup,
not a replacement for either tool.

[Purpose and scope](docs/purpose.md) defines the problem, user outcomes, and
criteria for deciding what belongs in gh-qw.

## Install

```sh
gh extension install daiksud/gh-qw
```

Prebuilt binaries are provided for macOS arm64 (Apple Silicon), Linux amd64,
and Windows amd64.

The complete command set requires Git 2.42.0 or newer and GitHub CLI 2.88.0 or
newer. Git must be on `PATH`; gh is resolved through `GH_PATH`, then `PATH`.
Configure authentication with `gh auth login` for network operations.
Install `fzf` on `PATH` to choose repositories when cloning by owner or partial
name, local directories with `list`, and cleanup targets with argumentless
`remove`.

To enable `add --cd` and `list --cd` in Zsh, put this in `~/.zshrc` (use `bash` and
`~/.bashrc` for Bash):

```sh
eval "$(gh qw shell-init zsh)"
```

Reload this integration after updating gh-qw. The opt-in shell function handles
navigation for `gh qw add --cd` and `gh qw list --cd`. Other `gh` commands
continue to use the normal GitHub CLI.

## Quick start

```sh
gh qw clone cli/cli
gh qw add --cd ~/projects/my-api
gh qw list --full-path
gh qw add --worktree --cd -R cli/cli -b feature/docs
gh qw list --all
gh qw list --all --cd
```

To find a repository before cloning, run `gh qw clone cli`. This lists the
owner's repositories, or opens `fzf` to choose one when it is installed.

To resume local work, `gh qw list --cd` selects a repository and enters it;
`--all` also offers linked worktrees. Ordinary `list` opens fzf when stdout is
a terminal and fzf is installed. Use `--fzf=false` for a plain list, or `--fzf`
to select while piping or capturing the result.

Main repositories live at `<root>/<host>/<owner>/<repo>`. Linked worktrees
live at `<root>/worktrees/<unique-name>/<repo>`, with the default root `~/ghqw`.
The name combines `host-owner-repo-branch`, replacing punctuation (including
dots and slashes) with hyphens. If occupied, `-1`, `-2`, and so on are tried
automatically. The original Git branch name is unchanged.

If you already keep checkouts in this layout, run `gh qw add --all` to register
them in place. It prints newly registered paths and warns about entries it skips.
You can run it again after adding more checkouts.

Optional configuration in `~/.config/ghqw/config.toml`:

```toml
root = "~/ghqw"
```

`GHQW_ROOT` overrides `root`; worktrees always use its `worktrees`
subdirectory. Registered checkouts may live elsewhere. Root and XDG locations
are described in the
[configuration reference](docs/configuration.md).

## Commands

| Command | Result |
| --- | --- |
| `clone` | Acquire and register a new repository; supply an owner to list or choose a repository. |
| `add` | Register a local repository or use `--all` for the configured layout. Use `--move` to relocate one checkout, `--worktree` to add a linked worktree, or `--cd` to navigate to a single result. |
| `list` | List or select registered repositories; `--worktree` selects worktrees, `--gone` filters them, `--all` includes both, and `--cd` enters the selected directory. |
| `forget` | Unregister a repository without deleting its files. |
| `root` | Print the repository placement root. |
| `remove` | Remove a repository, one linked worktree, or gone-upstream worktrees; omit the target to choose with `fzf`. |

Use native `git worktree prune` for stale Git worktree metadata; gh-qw does not
own a separate pruning policy.

See the [CLI reference](docs/cli.md) for exact arguments, output, exit statuses,
and safety conditions. Documentation describes the current implementation.

[Documentation index](docs/README.md) · [Contributing](docs/contributing.md) · [MIT license](LICENSE)
