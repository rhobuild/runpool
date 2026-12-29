// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"slices"
	"testing"
)

// Each suite of the real GitHub holds with the values that its workflow gives. Without them
// its tests skip, and then nothing was asked. One that starts containers does it on no
// machine that stays.
func TestASuiteOfGitHubThatLacksSomethingDoesNotHold(t *testing.T) {
	const (
		app   = "func TestApp(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_CONTRACT_APP_CLIENT_ID\") == \"\" {\n\t\tt.Skip(\"it is not set\")\n\t}\n}\n"
		looks = "func TestEveryContractFixtureIsInstalled(t *testing.T) {}\n\n"
		stays = "func TestStays(t *testing.T) { _ = os.WriteFile(\"../../../engine/containers/a-runner\", nil, 0o600) }\n"
		other = "func TestEveryContractFixtureIsInstalled(t *testing.T) { t.Error(\"another workflow\") }\n\n"
		seen  = "func TestObservation(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_CONTRACT_APP_CLIENT_ID\") == \"\" {\n\t\tt.Skip(\"it is not set\")\n\t}\n}\n"
	)
	tagged := "//go:build " + tags + "\n\n" + aSuite
	const hosted, own = "github-hosted", "self-hosted"
	for name, test := range map[string]struct {
		check          string
		folder, text   string
		value, machine string
		want           []string
		code           code
	}{
		"jobs":                              {"jobs", realJobs, aSuite + app, "a value", hosted, nil, holds},
		"jobs with no App":                  {"jobs", realJobs, aSuite + app, "", hosted, []string{realJobs + "/a_test.go:10: TestApp was skipped: it is not set"}, partial},
		"jobs on a runner of our own":       {"jobs", realJobs, aSuite + app, "a value", own, []string{realJobs + needsThrownAway}, partial},
		"answers":                           {"answers", answers, aSuite + app, "a value", own, nil, holds},
		"observations":                      {"observations", contract, tagged + seen, "a value", own, nil, holds},
		"the contract":                      {"contract", contract, aSuite + looks + app, "a value", hosted, nil, holds},
		"the contract of another workflow":  {"contract", contract, aSuite + other + stays, "a value", hosted, []string{contract + "/a_test.go:10: TestEveryContractFixtureIsInstalled: another workflow"}, broken},
		"the contract that leaves a runner": {"contract", contract, aSuite + looks + stays, "a value", hosted, []string{contract + ": its tests leave the container a-runner"}, broken},
		"the contract on a runner of ours":  {"contract", contract, aSuite + looks + app, "a value", own, []string{contract + needsThrownAway}, partial},
	} {
		t.Run(name, func(t *testing.T) {
			planted := engined(t, map[string]string{built: "to come", test.folder + "/a_test.go": test.text,
				host + "containers/before": "", host + "networks/bridge": "", host + "volumes/before": ""})
			draw(t, planted.path(built), "runs")
			t.Setenv("GITHUB_ACTIONS", "true")
			t.Setenv("RUNNER_ENVIRONMENT", test.machine)
			t.Setenv("RUNPOOL_CONTRACT_APP_CLIENT_ID", test.value)
			v := judged(t, planted, test.check)
			same(t, slices.Concat(shown(v.problems), v.left), test.want...)
			if v.code() != test.code || v.err != nil {
				t.Errorf("it ended with %d, %v; want %d", v.code(), v.err, test.code)
			}
		})
	}
}
