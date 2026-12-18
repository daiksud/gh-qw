package tests

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestCLIAddAllRegistersOnlyNewCheckoutsInLayoutOrder(t *testing.T) {
	fixture := newCLIFixture(t)
	widget := filepath.Join(fixture.repository, testIdentity)
	tool := filepath.Join(fixture.repository, "ghe.example.com", "team", "tool")
	fixture.initRepository(t, widget, "git@github.com:acme/widget.git", false)
	fixture.initRepository(t, tool, "https://ghe.example.com/team/tool", false)
	fixture.runGit(t, tool, "remote", "rename", "origin", "upstream")
	linked := filepath.Join(fixture.worktreeRoot, "github-com-acme-widget-topic", "widget")
	fixture.runGit(t, widget, "worktree", "add", "-b", "topic", linked)

	before := fixture.runCLI(t, "list")
	assertStatus(t, before, 0)
	assertStdout(t, before, "")

	added := fixture.runCLI(t, "add", "--all")
	assertStatus(t, added, 0)
	assertStdout(t, added, filepath.ToSlash(tool)+"\n"+filepath.ToSlash(widget)+"\n")
	assertStderr(t, added, "")

	again := fixture.runCLI(t, "add", "--all")
	assertStatus(t, again, 0)
	assertStdout(t, again, "")
	assertStderr(t, again, "")
	listed := fixture.runCLI(t, "list")
	assertStatus(t, listed, 0)
	assertStdout(t, listed, "ghe.example.com/team/tool\n"+testIdentity+"\n")
	assertPathExists(t, filepath.Join(linked, "tracked.txt"))
}

func TestCLIAddAllWarnsAndContinuesPastInvalidEntries(t *testing.T) {
	fixture := newCLIFixture(t)
	host := filepath.Join(fixture.repository, "github.com")
	owner := filepath.Join(host, "acme")
	widget := filepath.Join(owner, "widget")
	fixture.initRepository(t, widget, "https://"+testIdentity, false)

	file := filepath.Join(fixture.repository, ".DS_Store")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	badOwner := filepath.Join(host, "bad owner")
	badHost := filepath.Join(fixture.repository, "bad_host")
	badName := filepath.Join(owner, "suffix.git")
	plain := filepath.Join(owner, "plain")
	for _, path := range []string{badHost, badOwner, badName, plain} {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	misplaced := filepath.Join(host, "misplaced")
	fixture.runGit(t, "", "init", misplaced)
	bare := filepath.Join(owner, "bare")
	fixture.runGit(t, "", "init", "--bare", bare)
	linked := filepath.Join(owner, "linked")
	fixture.runGit(t, widget, "worktree", "add", "--detach", linked)
	emptyURL := filepath.Join(owner, "empty")
	fixture.runGit(t, "", "init", emptyURL)
	fixture.runGit(t, emptyURL, "config", "remote.origin.url", "https://github.com/acme/empty")
	fixture.runGit(t, emptyURL, "config", "url..insteadOf", "https://github.com/acme/empty")
	noRemote := filepath.Join(owner, "local")
	fixture.runGit(t, "", "init", noRemote)
	mismatch := filepath.Join(owner, "mismatch")
	fixture.initRepository(t, mismatch, "https://github.com/other/mismatch", false)
	invalid := filepath.Join(owner, "invalid")
	fixture.initRepository(t, invalid, "https://user:private-token@github.com/acme/invalid", false)

	rejected := filepath.Join(owner, "rejected")
	fixture.initRepository(t, rejected, "https://private-token:x-oauth-basic@github.com/acme/rejected", false)
	fixture.runGit(t, rejected, "config", "transfer.credentialsInUrl", "die")

	result := fixture.runCLI(t, "add", "--all")
	assertStatus(t, result, 0)
	assertStdout(t, result, filepath.ToSlash(widget)+"\n")
	for _, path := range []string{
		file, badHost, badOwner, badName, plain, misplaced, bare, linked, emptyURL, noRemote, mismatch, invalid, rejected,
	} {
		assertAddAllWarning(t, result.stderr, path)
		assertPathExists(t, path)
	}
	if strings.Contains(result.stderr, "private-token") {
		t.Fatal("remote credentials in diagnostic")
	}
	listed := fixture.runCLI(t, "list")
	assertStatus(t, listed, 0)
	assertStdout(t, listed, testIdentity+"\n")
}

func TestCLIAddAllWarnsAboutStrayGitDirectoryAndRegistersSiblings(t *testing.T) {
	fixture := newCLIFixture(t)
	owner := filepath.Join(fixture.repository, "github.com", "acme")
	repo := filepath.Join(owner, "widget")
	fixture.initRepository(t, repo, "https://"+testIdentity, false)
	stray := filepath.Join(owner, ".git")
	if err := os.Mkdir(stray, 0o755); err != nil {
		t.Fatal(err)
	}

	result := fixture.runCLI(t, "add", "--all")
	assertStatus(t, result, 0)
	assertStdout(t, result, filepath.ToSlash(repo)+"\n")
	assertAddAllWarning(t, result.stderr, stray)
}

func TestCLIAddAllStopsAtCheckoutWhenGitDiscoveryFails(t *testing.T) {
	fixture := newCLIFixture(t)
	owner := filepath.Join(fixture.repository, "github.com", "acme")
	fixture.runGit(t, "", "init", owner)
	fixture.initRepository(t, filepath.Join(owner, "widget"), "https://"+testIdentity, false)
	// Ordinary discovery fails, but the Git directory still identifies a checkout.
	if err := os.WriteFile(filepath.Join(owner, ".git", "config"), []byte("[incomplete\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	result := fixture.runCLI(t, "add", "--all")
	assertStatus(t, result, 0)
	assertStdout(t, result, "")
	assertAddAllWarning(t, result.stderr, owner)
	assertStdout(t, fixture.runCLI(t, "list"), "")
}

func TestCLIAddAllStopsAtMisplacedLinkedCheckout(t *testing.T) {
	fixture := newCLIFixture(t)
	source := filepath.Join(fixture.base, "source")
	fixture.initRepository(t, source, "https://github.com/acme/source", false)
	owner := filepath.Join(fixture.repository, "github.com", "acme")
	fixture.runGit(t, source, "worktree", "add", "--detach", owner)
	fixture.initRepository(t, filepath.Join(owner, "widget"), "https://"+testIdentity, false)

	result := fixture.runCLI(t, "add", "--all")
	assertStatus(t, result, 0)
	assertStdout(t, result, "")
	assertAddAllWarning(t, result.stderr, owner)
	assertStdout(t, fixture.runCLI(t, "list"), "")
}

func TestCLIAddAllSkipsSymlinkedOwner(t *testing.T) {
	fixture := newCLIFixture(t)
	outside := filepath.Join(fixture.base, "outside")
	fixture.initRepository(t, filepath.Join(outside, "widget"), "https://"+testIdentity, false)
	host := filepath.Join(fixture.repository, "github.com")
	if err := os.Mkdir(host, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(host, "acme")
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
	result := fixture.runCLI(t, "add", "--all")
	assertStatus(t, result, 0)
	assertStdout(t, result, "")
	assertAddAllWarning(t, result.stderr, link)
	listed := fixture.runCLI(t, "list")
	assertStatus(t, listed, 0)
	assertStdout(t, listed, "")
}

func assertAddAllWarning(t *testing.T, stderr, path string) {
	t.Helper()
	quoted := strconv.Quote(filepath.ToSlash(path))
	for line := range strings.Lines(stderr) {
		if strings.Contains(line, "warning:") && strings.Contains(line, quoted) {
			return
		}
	}
	t.Errorf("missing warning for %s in stderr:\n%s", quoted, stderr)
}
