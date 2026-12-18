package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Exercise the actual credential-free Linux aggregate, not a duplicate of its
// predicate. Hosted event delivery and cancellation remain separate evidence.
func TestNativePRCheckAggregate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the native aggregate runs on Linux, not Windows")
	}
	data, err := os.ReadFile(filepath.Join("..", ".github", "workflows", "ci-pr.yml"))
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(data)
	for _, forbidden := range []string{"gh pr ready", "pull-requests: write", "contents: write"} {
		if strings.Contains(workflow, forbidden) {
			t.Fatalf("product CI must preserve PR readiness and use read-only permissions, found %q", forbidden)
		}
	}
	_, aggregate, ok := strings.Cut(workflow, "\n  ci-pr:\n")
	if !ok {
		t.Fatal("missing native aggregate")
	}
	names := []string{"resolve", "commit-stage", "acceptance-stage"}
	for _, required := range []string{
		"    needs: [" + strings.Join(names, ", ") + "]\n",
		"    if: always()\n",
		"    permissions: {}\n",
		"          RESULTS: ${{ toJSON(needs) }}\n",
	} {
		if !strings.Contains(aggregate, required) {
			t.Fatalf("missing aggregate contract %q", required)
		}
	}
	for _, forbidden := range []string{"GH_TOKEN", "statuses: write", "gh api", "uses:", "continue-on-error", "!cancelled()"} {
		if strings.Contains(aggregate, forbidden) {
			t.Fatalf("unsafe or nonblocking aggregate contract %q", forbidden)
		}
	}
	if !strings.Contains(workflow, "types: [opened, synchronize, reopened]\n") ||
		strings.Contains(workflow, "edited") ||
		!strings.Contains(workflow, "group: ci-pr-${{ github.event.pull_request.number }}\n") ||
		strings.Contains(workflow, "github.sha") ||
		strings.Count(workflow, "${{ github.event.pull_request.head.sha }}") != 7 {
		t.Fatal("product CI must validate immutable HEAD only on product events")
	}
	_, block, ok := strings.Cut(aggregate, "        run: |\n")
	if !ok {
		t.Fatal("missing aggregate script")
	}
	var script strings.Builder
	for _, line := range strings.Split(block, "\n") {
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "          ") {
			t.Fatal("unexpected trailing aggregate content")
		}
		script.WriteString(strings.TrimPrefix(line, "          ") + "\n")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("jq"); err != nil {
		t.Fatal(err)
	}
	run := func(t *testing.T, affected, result string, wantOK bool) {
		t.Helper()
		results := map[string]map[string]string{}
		for _, name := range names {
			value := "success"
			if name == affected {
				if result == "missing" {
					continue
				}
				value = result
			}
			results[name] = map[string]string{"result": value}
		}
		encoded, err := json.Marshal(results)
		if err != nil {
			t.Fatal(err)
		}
		isolated := t.TempDir()
		cmd := exec.Command(bash, "-euo", "pipefail", "-c", script.String())
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + isolated, "XDG_CONFIG_HOME=" + isolated, "GH_CONFIG_DIR=" + isolated, "RESULTS=" + string(encoded)}
		output, err := cmd.CombinedOutput()
		if (err == nil) != wantOK {
			t.Fatalf("success=%t, want=%t: %v %s", err == nil, wantOK, err, output)
		}
	}
	t.Run("all-success", func(t *testing.T) { run(t, "", "", true) })
	for _, name := range names {
		for _, result := range []string{"failure", "skipped", "cancelled", "missing"} {
			t.Run(fmt.Sprintf("%s-%s", name, result), func(t *testing.T) { run(t, name, result, false) })
		}
	}
}
