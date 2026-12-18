package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/daiksud/gh-qw/internal/local"
	movementpkg "github.com/daiksud/gh-qw/internal/movement"
	"github.com/daiksud/gh-qw/internal/physicalpath"
	rootpkg "github.com/daiksud/gh-qw/internal/root"
	"github.com/spf13/cobra"
)

// AddDependencies supplies the existing native Git and gh operations for
// registering a checkout in place, moving it, or adding a linked worktree.
type AddDependencies struct {
	Resolver RootResolver
	Git      RepositoryMoveGit
	Move     RepositoryMoveDependencies
	Worktree WorktreeAddDependencies
	Registry LocationRegistry
	Stdout   io.Writer
	Stderr   io.Writer
	Getwd    func() (string, error)
}

// NewAddCommand adds an existing local repository to gh-qw's explicit location
// registry. With --worktree it selects a registered repository and delegates
// creation of its linked worktree to Git.
func NewAddCommand(deps AddDependencies) *cobra.Command {
	deps.Registry = commandRegistry(deps.Registry)
	if deps.Worktree.Registry == nil {
		deps.Worktree.Registry = deps.Registry
	}
	deps.Stdout = commandStdout(deps.Stdout)
	deps.Stderr = commandStderr(deps.Stderr)
	if deps.Resolver == nil {
		deps.Resolver = rootpkg.NewResolver()
	}
	if deps.Getwd == nil {
		deps.Getwd = os.Getwd
	}
	movement := deps.Move
	if movement.Resolver == nil {
		movement.Resolver = deps.Resolver
	}
	if movement.Git == nil {
		movement.Git = deps.Git
	}
	if movement.Registry == nil {
		movement.Registry = deps.Registry
	}
	if movement.Getwd == nil {
		movement.Getwd = deps.Getwd
	}
	if movement.Stdout == nil {
		movement.Stdout = deps.Stdout
	}
	if movement.Stderr == nil {
		movement.Stderr = deps.Stderr
	}
	repositoryMoveApplyDefaults(&movement)

	var all, move, worktree, makeBranch, resetBranch, detach, orphan, force, changeDirectory bool
	var selector string
	command := &cobra.Command{
		Use:           "add {--all | [--move] <path> | --worktree <slot> [start-point]}",
		Short:         "Register existing repositories or add a linked worktree",
		SilenceErrors: true,
		SilenceUsage:  true,
		Args: func(command *cobra.Command, args []string) error {
			worktreeOptions := command.Flags().Changed("repo") || makeBranch || resetBranch || detach || orphan || force
			if all {
				if len(args) != 0 || move || worktree || worktreeOptions || changeDirectory {
					return newCommandUsageError(errors.New("--all takes no arguments and cannot be combined with other add modes or options"))
				}
				return nil
			}
			if changeDirectory && os.Getenv("GHQW_SHELL_CD") != "1" {
				return newCommandUsageError(errors.New("--cd requires shell integration; initialize with eval \"$(gh qw shell-init zsh)\" (or bash)"))
			}
			if worktree {
				if move {
					return newCommandUsageError(errors.New("--move cannot be combined with --worktree"))
				}
				if err := cobra.RangeArgs(1, 2)(command, args); err != nil {
					return newCommandUsageError(err)
				}
				modeCount := 0
				for _, enabled := range []bool{makeBranch, resetBranch, detach, orphan} {
					if enabled {
						modeCount++
					}
				}
				if modeCount > 1 {
					return newCommandUsageError(errors.New("-b, -B, --detach and --orphan are mutually exclusive"))
				}
				if orphan && len(args) == 2 {
					return newCommandUsageError(errors.New("--orphan cannot have a start point"))
				}
				if err := local.ValidateSlotLayout(command.Context(), args[0]); err != nil {
					if errors.Is(err, local.ErrInvalidBranch) {
						return newCommandUsageError(err)
					}
					return err
				}
				return nil
			}
			if err := cobra.ExactArgs(1)(command, args); err != nil {
				return newCommandUsageError(err)
			}
			if worktreeOptions {
				return newCommandUsageError(errors.New("worktree-specific flags require --worktree"))
			}
			return nil
		},
		RunE: func(command *cobra.Command, args []string) error {
			if worktree {
				if err := local.ValidateSlot(command.Context(), args[0]); err != nil {
					if errors.Is(err, local.ErrInvalidBranch) {
						return newCommandUsageError(err)
					}
					return err
				}
				runtime := worktreeAddPrepareRuntime(deps.Worktree)
				mode := worktreeAddModeAutomatic
				switch {
				case makeBranch:
					mode = worktreeAddModeNew
				case resetBranch:
					mode = worktreeAddModeReset
				case detach:
					mode = worktreeAddModeDetach
				case orphan:
					mode = worktreeAddModeOrphan
				}
				request := worktreeAddRequest{
					selector:    selector,
					selectorSet: command.Flags().Changed("repo"),
					branch:      args[0],
					mode:        mode,
					force:       force,
				}
				if len(args) == 2 {
					request.commitish = args[1]
				}
				return worktreeAddRun(command.Context(), runtime, request)
			}
			movement.Registry = deps.Registry
			if all {
				movement.Stdout, movement.Stderr = command.OutOrStdout(), command.ErrOrStderr()
				return addAllRepositories(command.Context(), movement)
			}
			return addRepository(command.Context(), movement, deps.Registry, args[0], move, command.OutOrStdout())
		},
	}
	flags := command.Flags()
	flags.BoolVar(&all, "all", false, "Register matching <host>/<owner>/<repo> checkouts under the configured root")
	flags.BoolVar(&move, "move", false, "Move an existing repository into the configured root")
	flags.BoolVar(&worktree, "worktree", false, "Create a linked Git worktree instead of registering a repository")
	flags.BoolVar(&changeDirectory, "cd", false, "Change the invoking shell's directory after success (requires shell-init)")
	flags.StringVarP(&selector, "repo", "R", "", "Select the repository for a linked worktree")
	flags.BoolVarP(&makeBranch, "b", "b", false, "Create a new worktree branch")
	flags.BoolVarP(&resetBranch, "B", "B", false, "Create or reset a worktree branch")
	flags.BoolVar(&detach, "detach", false, "Create a detached worktree")
	flags.BoolVar(&orphan, "orphan", false, "Create an unborn worktree branch")
	flags.BoolVarP(&force, "force", "f", false, "Pass one force level to Git when adding a worktree")
	command.SetOut(deps.Stdout)
	command.SetErr(deps.Stderr)
	return command
}

func addRepository(ctx context.Context, deps RepositoryMoveDependencies, store LocationRegistry, source string, move bool, stdout io.Writer) error {
	roots, err := deps.Resolver.Resolve()
	if err != nil {
		return err
	}
	if move {
		item, err := repositoryMovePlanSingle(ctx, deps, roots, source)
		if err != nil {
			return fmt.Errorf("plan repository move: %w", err)
		}
		entries, err := store.List()
		if err != nil {
			return fmt.Errorf("read registered locations before move: %w", err)
		}
		if previous, found := entries[item.identity]; found {
			equal, compareErr := (physicalpath.Filesystem{}).Equivalent(previous, item.source)
			if compareErr != nil {
				return fmt.Errorf("compare registered location before move: %w", compareErr)
			}
			if !equal {
				return fmt.Errorf("repository %q is registered at %q instead of move source %q", item.identity, previous, item.source)
			}
		}
		moved, err := repositoryMoveExecute(ctx, deps, roots, item)
		if err != nil {
			return err
		}
		if !moved {
			return fmt.Errorf("repository %q was not moved", item.identity)
		}
		if _, err := store.Register(item.identity, item.destination); err != nil {
			return fmt.Errorf("repository moved to %q but registration failed: %w", item.destination, err)
		}
		return commandWritePath(stdout, item.destination)
	}

	absolute, err := repositoryMoveAbsoluteInput(source, deps.Getwd)
	if err != nil {
		return err
	}
	snapshot, err := movementpkg.InspectRepository(ctx, absolute, deps.Git, deps.Filesystem)
	if err != nil {
		return fmt.Errorf("inspect repository to add: %w", err)
	}
	spec, err := repositoryMoveRemoteSpec(ctx, deps.Git, snapshot.Path, roots.RepositoryRoot)
	if err != nil {
		return fmt.Errorf("identify repository to add: %w", err)
	}
	if _, err := store.Register(spec.Identity.String(), snapshot.Path); err != nil {
		return fmt.Errorf("register repository location: %w", err)
	}
	return commandWritePath(stdout, snapshot.Path)
}
