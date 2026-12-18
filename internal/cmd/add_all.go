package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/daiksud/gh-qw/internal/fsidentity"
	"github.com/daiksud/gh-qw/internal/gitcmd"
	"github.com/daiksud/gh-qw/internal/movement"
	"github.com/daiksud/gh-qw/internal/registry"
	"github.com/daiksud/gh-qw/internal/repospec"
)

type layoutDirectory struct {
	path string
	info os.FileInfo
}

// Check the entire chain before descending and again after Git returns.
// A replacement can otherwise redirect a later sibling outside the layout.
func checkLayoutDirectories(dirs []layoutDirectory) error {
	for _, dir := range dirs {
		info, err := os.Lstat(dir.path)
		if err != nil {
			return fmt.Errorf("recheck repository layout: %w", err)
		}
		if !os.SameFile(dir.info, info) {
			return fmt.Errorf("repository layout directory changed: %q", dir.path)
		}
	}
	return nil
}

type addAllScan struct {
	root      string
	deps      RepositoryMoveDependencies
	probeGit  RepositoryMoveGit
	conflicts []error
}

func addAllRepositories(ctx context.Context, deps RepositoryMoveDependencies) error {
	roots, err := deps.Resolver.Resolve()
	if err != nil {
		return err
	}
	scan := addAllScan{root: roots.RepositoryRoot, deps: deps, probeGit: deps.Git}
	// Expected probe failures can include credentials or misleading fatal
	// diagnostics. Emit a path-specific warning without changing the shared runner.
	if runner, ok := deps.Git.(*gitcmd.Runner); ok {
		quiet := *runner
		quiet.Stderr = io.Discard
		scan.probeGit = &quiet
	}
	err = scan.walk(ctx, scan.root, nil)
	return errors.Join(append(scan.conflicts, err)...)
}

func (s *addAllScan) warn(path, reason string) error {
	line := fmt.Sprintf("warning: skipping %q: %s\n", filepath.ToSlash(path), reason)
	if err := commandWriteAll(s.deps.Stderr, []byte(line)); err != nil {
		return fmt.Errorf("write registration warning: %w", err)
	}
	return nil
}

// Walk only layout directories. A misplaced checkout is a single skipped
// entry, even if its contents resemble a valid layout.
func (s *addAllScan) walk(ctx context.Context, dir string, parents []layoutDirectory) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkLayoutDirectories(parents); err != nil {
		return err
	}
	info, err := fsidentity.Capture(dir, os.Lstat, os.SameFile)
	if err != nil {
		return fmt.Errorf("inspect repository layout: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("repository layout directory changed: %q", dir)
	}
	depth := len(parents)
	parents = append(parents, layoutDirectory{dir, info})
	validate := [...]func(string) error{repospec.ValidateHost, repospec.ValidateOwner, repospec.ValidateRepository}
	if depth == len(validate) {
		return s.register(ctx, dir, parents)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read repository layout: %w", err)
	}
	if depth > 0 {
		if len(entries) == 0 {
			return s.warn(dir, "empty layout directory")
		}
		for _, entry := range entries {
			if entry.Name() != ".git" || (!entry.IsDir() && !entry.Type().IsRegular()) {
				continue
			}
			// Check the marker itself. Ordinary discovery can fail for a real
			// checkout because of ownership or configuration errors.
			_, err := s.probeGit.OutputDir(ctx, dir, "rev-parse", "--resolve-git-dir", ".git")
			if err == nil {
				return s.warn(dir, "expected a checkout at <host>/<owner>/<repo> depth")
			}
			if _, exited := gitcmd.CommandExitCode(err); !exited || ctx.Err() != nil {
				return fmt.Errorf("inspect Git metadata at %q: %w", dir, err)
			}
			break
		}
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(dir, entry.Name())
		if entry.Type()&os.ModeSymlink != 0 {
			err = s.warn(path, "symbolic link")
		} else if !entry.IsDir() {
			err = s.warn(path, "expected a directory")
		} else if depth == 0 && entry.Name() == "worktrees" {
			continue
		} else if entry.Name() == ".git" {
			err = s.warn(path, "unexpected Git metadata in the repository layout")
		} else if invalid := validate[depth](entry.Name()); invalid != nil {
			err = s.warn(path, invalid.Error())
		} else {
			err = s.walk(ctx, path, parents)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *addAllScan) register(ctx context.Context, path string, parents []layoutDirectory) error {
	// Avoid asking Git to probe unrelated directories as bare repositories.
	gitDir := filepath.Join(path, ".git")
	info, err := os.Lstat(gitDir)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !info.IsDir()) {
		return s.warn(path, "expected a main checkout with a .git directory")
	}
	if err != nil {
		return fmt.Errorf("inspect checkout %q: %w", path, err)
	}
	if err := fsidentity.Prime(info, os.SameFile); err != nil {
		return fmt.Errorf("capture Git directory identity at %q: %w", gitDir, err)
	}
	parents = append(parents, layoutDirectory{gitDir, info})
	snapshot, err := movement.InspectRepository(ctx, path, s.deps.Git, s.deps.Filesystem)
	if errors.Is(err, movement.ErrNotRepository) || errors.Is(err, movement.ErrBareRepository) ||
		errors.Is(err, movement.ErrLinkedRepository) {
		return s.warn(path, "expected a nonbare main Git checkout")
	}
	if err != nil {
		return fmt.Errorf("inspect checkout %q: %w", path, err)
	}
	if snapshot.Path != path {
		return fmt.Errorf("checkout path changed during scan: %q", path)
	}
	spec, err := repositoryMoveRemoteSpec(ctx, s.probeGit, path, s.root)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, errNoRepositoryRemote):
		return s.warn(path, err.Error())
	case errors.Is(err, repospec.ErrUsage), errors.Is(err, errInvalidRemoteURL):
		// The parser's input may contain credentials.
		return s.warn(path, "invalid repository remote")
	case err != nil:
		var commandErr *gitcmd.CommandError
		if errors.As(err, &commandErr) {
			return fmt.Errorf("identify checkout %q: %w", path, commandErr)
		}
		return fmt.Errorf("identify checkout %q: %w", path, err)
	}
	if filepath.Join(s.root, spec.Host, spec.Owner, spec.Repo) != path {
		return s.warn(path, fmt.Sprintf("remote identity %q does not match the directory layout", spec.Identity))
	}

	if err := checkLayoutDirectories(parents); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	added, err := s.deps.Registry.Register(spec.Identity.String(), path)
	if err != nil {
		err = fmt.Errorf("register %q: %w", path, err)
		if !errors.Is(err, registry.ErrConflict) {
			return err
		}
		s.conflicts = append(s.conflicts, err)
		return nil
	}
	if added {
		if err := commandWritePath(s.deps.Stdout, path); err != nil {
			return fmt.Errorf("registered %q but could not write the result: %w", path, err)
		}
	}
	return nil
}
