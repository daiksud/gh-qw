package cmd_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/daiksud/gh-qw/internal/cmd"
	"github.com/daiksud/gh-qw/internal/registry"
	rootpkg "github.com/daiksud/gh-qw/internal/root"
	"github.com/daiksud/gh-qw/internal/testregistry"
)

func TestAddAllPreservesConflictsAndRegistersIndependentCheckouts(t *testing.T) {
	root := moveTestPhysical(t, t.TempDir())
	first := filepath.Join(root, "github.com", "acme", "a")
	last := filepath.Join(root, "github.com", "acme", "b")
	moveTestInitRepository(t, first, "https://github.com/acme/a")
	moveTestInitRepository(t, last, "https://github.com/acme/b")
	previous := t.TempDir()
	store := testregistry.New(t)
	if _, err := store.Register("github.com/acme/a", previous); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	command := cmd.NewAddCommand(cmd.AddDependencies{
		Resolver: managedRootResolver{rootpkg.Result{RepositoryRoot: root}},
		Registry: store, Git: moveTestGitRunner(t, io.Discard),
		Stdout: &out, Stderr: io.Discard,
	})
	command.SetArgs([]string{"--all"})
	err := command.Execute()
	if !errors.Is(err, registry.ErrConflict) || cmd.ExitCode(err) != 1 || out.String() != filepath.ToSlash(last)+"\n" {
		t.Fatalf("add --all = %v, stdout %q", err, out.String())
	}
	entries, err := store.List()
	if err != nil || len(entries) != 2 || entries["github.com/acme/a"] != previous || entries["github.com/acme/b"] != last {
		t.Fatalf("registered locations = %v, %v", entries, err)
	}
}

func TestAddAllStopsOnOperationalFailure(t *testing.T) {
	root := moveTestPhysical(t, t.TempDir())
	first := filepath.Join(root, "github.com", "acme", "a")
	moveTestInitRepository(t, first, "https://github.com/acme/a")
	moveTestInitRepository(t, filepath.Join(root, "github.com", "acme", "b"), "https://github.com/acme/b")
	if err := os.WriteFile(filepath.Join(root, ".DS_Store"), nil, 0600); err != nil {
		t.Fatal(err)
	}

	for _, failure := range []string{"warning", "output", "Git startup", "registry"} {
		t.Run(failure, func(t *testing.T) {
			store := testregistry.New(t)
			git := moveTestGitRunner(t, io.Discard)
			deps := cmd.AddDependencies{
				Resolver: managedRootResolver{rootpkg.Result{RepositoryRoot: root}},
				Registry: store, Git: git, Stdout: io.Discard, Stderr: io.Discard,
			}
			want := errors.New("write failed")
			switch failure {
			case "warning":
				deps.Stderr = failingWriter{want}
			case "output":
				deps.Stdout = failingWriter{want}
			case "Git startup":
				git.runner.Executable = filepath.Join(t.TempDir(), "missing-git.exe")
				want = os.ErrNotExist
			case "registry":
				store.OnRegister = func(string, string) error { return want }
			}
			command := cmd.NewAddCommand(deps)
			command.SetArgs([]string{"--all"})
			err := command.Execute()
			if !errors.Is(err, want) || cmd.ExitCode(err) != 1 {
				t.Fatalf("add --all = %v, want %v and status 1", err, want)
			}
			entries, readErr := store.List()
			if readErr != nil {
				t.Fatal(readErr)
			}
			if failure == "output" {
				if len(entries) != 1 || entries["github.com/acme/a"] != first || !strings.Contains(err.Error(), "registered") {
					t.Fatalf("completed registration not preserved or reported: %v, %v", entries, err)
				}
			} else if len(entries) != 0 {
				t.Fatalf("unexpected registrations: %v", entries)
			}
		})
	}
}

type addAllSwapGit struct {
	cmd.RepositoryMoveGit
	swap func()
}

func (git *addAllSwapGit) OutputDir(ctx context.Context, dir string, args ...string) ([]byte, error) {
	output, err := git.RepositoryMoveGit.OutputDir(ctx, dir, args...)
	if err == nil && len(args) >= 2 && args[0] == "remote" && args[1] == "get-url" && git.swap != nil {
		git.swap()
		git.swap = nil
	}
	return output, err
}

func TestAddAllRefusesDirectoryReplacementDuringGitInspection(t *testing.T) {
	for _, replace := range []string{"owner", ".git"} {
		t.Run(replace, func(t *testing.T) {
			base := moveTestPhysical(t, t.TempDir())
			root := filepath.Join(base, "root")
			owner := filepath.Join(root, "github.com", "acme")
			repo := filepath.Join(owner, "app")
			moveTestInitRepository(t, repo, "https://github.com/acme/app")
			target := filepath.Join(repo, ".git")
			if replace == "owner" {
				target = owner
			}
			store := testregistry.New(t)
			git := &addAllSwapGit{RepositoryMoveGit: moveTestGitRunner(t, io.Discard), swap: func() {
				moved := filepath.Join(base, "moved")
				if err := os.Rename(target, moved); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(moved, target); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			}}
			var out bytes.Buffer
			command := cmd.NewAddCommand(cmd.AddDependencies{
				Resolver: managedRootResolver{rootpkg.Result{RepositoryRoot: root}},
				Registry: store, Git: git, Stdout: &out, Stderr: io.Discard,
			})
			command.SetArgs([]string{"--all"})
			err := command.Execute()
			entries, readErr := store.List()
			if git.swap != nil || cmd.ExitCode(err) != 1 || readErr != nil || len(entries) != 0 || out.Len() != 0 {
				t.Fatalf("add --all = %v, registered %v (%v), stdout %q", err, entries, readErr, out.String())
			}
		})
	}
}
