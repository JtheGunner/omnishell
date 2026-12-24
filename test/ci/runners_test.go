package ci_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The repository is public, so fork code must never reach a self-hosted machine:
// every job runs on a GitHub-hosted runner, without a switch back to self-hosted.
func TestWorkflowsUseOnlyGitHubHostedRunners(t *testing.T) {
	files, err := filepath.Glob("../../.github/workflows/*.yml")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no workflow files found")
	}
	runsOn := regexp.MustCompile(`(?m)^\s*runs-on:(.*)$`)
	hosted := regexp.MustCompile(`^ (ubuntu-latest|macos-latest)$`)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(file)
		if strings.Contains(string(data), "self-hosted") {
			t.Errorf("%s mentions a self-hosted runner", name)
		}
		matches := runsOn.FindAllStringSubmatch(string(data), -1)
		if len(matches) == 0 {
			t.Errorf("%s has no runs-on line", name)
		}
		for _, match := range matches {
			if !hosted.MatchString(match[1]) {
				t.Errorf("%s runs a job on%s, want a fixed GitHub-hosted runner", name, match[1])
			}
		}
	}
}
