// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// brokenRules has for each rule of the form the changes that break it, one for each thing
// that it asks for, in a store that has lived. There the scale set 1 serves, the image 1 is
// current and the image 2 waits. The runner 1 had a job and is removed, the runner 2 is
// registered, the runner 3 ended before it was provisioned and the runner 4 is new.
var brokenRules = map[string][]string{
	"host_id":              {"UPDATE host SET id = 2"},
	"host_instance":        {"UPDATE host SET instance = ''"},
	"host_admission_state": {"UPDATE host SET admission_state = 'half open'"},
	"host_json": slices.Concat(noList("host", "disks_json"), noList("host", "host_cidrs_json"), noObject("host", "engine_json"),
		noList("host", "isolation_unheard_json"), noList("host", "isolation_failures_json"), noList("host", "unserved_targets_json")),
	"host_disks": {
		"UPDATE host SET disks_measured_at = 0",
		"UPDATE host SET disks_error = ''",
		"UPDATE host SET disks_error_since = 0"},
	"host_host_cidrs": {"UPDATE host SET host_cidrs_applied_at = 0"},
	"host_isolation": {
		"UPDATE host SET checked_isolation_mode = ''",
		"UPDATE host SET isolation_checked_at = 0, isolation_unheard_json = '[]', isolation_failures_json = '[]', isolation_failing_since = 0",
		"UPDATE host SET isolation_checked_at = 0, checked_isolation_mode = '', isolation_unheard_json = '[]'",
		"UPDATE host SET isolation_failures_json = '[]'",
		"UPDATE host SET isolation_checked_at = 0, checked_isolation_mode = '', isolation_failures_json = '[]', isolation_failing_since = 0",
		"UPDATE host SET isolation_failing_since = 0"},
	"host_admission": {
		"UPDATE host SET admission_code = '', admission_message = ''",
		"UPDATE host SET admission_state = 'open'",
		"UPDATE host SET admission_state = 'open', admission_code = ''",
		"UPDATE host SET admission_changed_at = 0",
		"UPDATE host SET admission_state = 'unknown', admission_code = '', admission_message = ''"},

	"targets_server": {"UPDATE targets SET server = ''"},
	"targets_scope":  {"UPDATE targets SET scope = 'team' WHERE scope = 'organization'"},
	"targets_url":    {"UPDATE targets SET url = ''"},
	"targets_github_id": {
		"UPDATE targets SET github_id = 0 WHERE scope = 'organization'",
		"UPDATE targets SET github_id = -1 WHERE scope = 'organization'",
		"UPDATE targets SET github_id = 5 WHERE scope = 'enterprise'"},
	"targets_enterprise_slug": {
		"UPDATE targets SET enterprise_slug = 'example' WHERE scope = 'organization'",
		"UPDATE targets SET enterprise_slug = '' WHERE scope = 'enterprise'"},

	"scale_sets_identity": {
		"UPDATE scale_sets SET name = '' WHERE id = 1",
		"UPDATE scale_sets SET profile = '' WHERE id = 1",
		"UPDATE scale_sets SET architecture = '' WHERE id = 1"},
	"scale_sets_json": slices.Concat(noList("scale_sets", "additional_labels_json"), noObject("scale_sets", "labels_last_requested_at_json")),
	"scale_sets_runner_group_github_id": {
		"UPDATE scale_sets SET runner_group_github_id = 0",
		"UPDATE scale_sets SET runner_group_github_id = -1"},
	"scale_sets_runner_group_public": {"UPDATE scale_sets SET runner_group_public = 2 WHERE id = 1"},
	"scale_sets_state":               {"UPDATE scale_sets SET state = 'open' WHERE id = 1"},
	"scale_sets_github_id": {
		"UPDATE scale_sets SET github_id = 0 WHERE id = 1",
		"UPDATE scale_sets SET github_id = -1 WHERE id = 1"},
	"scale_sets_failed": {"UPDATE scale_sets SET state = 'failed', error_code = '', error_message = '', error_since = 0 WHERE id = 1"},
	"scale_sets_retired": {
		retired("error_code = '', error_message = '', error_since = 0", "session_error = ''", noRunnerError),
		retired("error_code = '', error_message = '', error_since = 0", "session_error = ''", noStartFailures),
		retired("error_code = '', error_message = '', error_since = 0", noRunnerError, noStartFailures),
		retired("session_error = ''", noRunnerError, noStartFailures)},
	"scale_sets_error": {
		"UPDATE scale_sets SET error_since = 0 WHERE id = 1",
		"UPDATE scale_sets SET error_code = '', error_message = '' WHERE id = 1",
		"UPDATE scale_sets SET error_code = '', error_since = 0 WHERE id = 1"},
	"scale_sets_assigned_jobs": {
		"UPDATE scale_sets SET assigned_jobs = -1 WHERE id = 1",
		"UPDATE scale_sets SET assigned_jobs_counted_at = 0 WHERE id = 1"},
	"scale_sets_start_failures": {
		"UPDATE scale_sets SET consecutive_start_failures = -1 WHERE id = 1",
		"UPDATE scale_sets SET consecutive_start_failures = 0, start_retry_at = 0 WHERE id = 1",
		"UPDATE scale_sets SET start_failing_since = 0 WHERE id = 1",
		"UPDATE scale_sets SET consecutive_start_failures = 0, start_failing_since = 0 WHERE id = 1"},
	"scale_sets_session_error": {"UPDATE scale_sets SET session_changed_at = 0 WHERE id = 1"},
	"scale_sets_runner_error": {
		"UPDATE scale_sets SET runner_error = '', runner_error_until = 0 WHERE id = 1",
		"UPDATE scale_sets SET runner_error_since = 0 WHERE id = 1",
		"UPDATE scale_sets SET runner_error_until = 0 WHERE id = 1",
		"UPDATE scale_sets SET runner_error = '', runner_error_since = 0 WHERE id = 1"},

	"runner_images_identity": {
		"UPDATE runner_images SET reference = '' WHERE digest = '1'",
		"UPDATE runner_images SET digest = '' WHERE digest = '1'"},
	"runner_images_state":             {"UPDATE runner_images SET state = 'old' WHERE digest = '1'"},
	"runner_images_runner_eol_source": {"UPDATE runner_images SET runner_eol_source = 'somebody'"},
	"runner_images_preexisting":       {"UPDATE runner_images SET preexisting = 2"},
	"runner_images_runner_version": {
		"UPDATE runner_images SET runner_version = '', runner_published_at = 0 WHERE digest = '1'",
		"UPDATE runner_images SET runner_version = '', runner_eol_at = 0, runner_eol_source = '' WHERE digest = '1'"},
	"runner_images_runner_eol": {
		"UPDATE runner_images SET runner_eol_source = '' WHERE digest = '1'",
		"UPDATE runner_images SET runner_eol_at = 0 WHERE digest = '1'"},
	"runner_images_check_passed": {
		"UPDATE runner_images SET check_passed_at = 0 WHERE digest = '1'",
		"UPDATE runner_images SET state = 'previous', check_passed_at = 0 WHERE digest = '1'",
		"UPDATE runner_images SET last_checked_at = 0 WHERE digest = '1'"},
	"runner_images_failed": {"UPDATE runner_images SET state = 'failed' WHERE digest = '2'"},
	"runner_images_error": {
		"UPDATE runner_images SET error_since = 0 WHERE digest = '1'",
		"UPDATE runner_images SET error_since = 1 WHERE digest = '2'",
		"UPDATE runner_images SET error_message = 'why' WHERE digest = '2'"},
	"runner_images_start_failures": {"UPDATE runner_images SET consecutive_start_failures = -1"},

	"runners_identity": {
		"UPDATE runners SET name = '' WHERE id = 2",
		"UPDATE runners SET profile = '' WHERE id = 2",
		"UPDATE runners SET image_reference = '' WHERE id = 2",
		"UPDATE runners SET image_digest = '' WHERE id = 2"},
	"runners_json":         noObject("runners", "job_json"),
	"runners_purpose":      {"UPDATE runners SET purpose = 'another'"},
	"runners_state":        {"UPDATE runners SET state = 'busy' WHERE id = 2"},
	"runners_scale_set_id": {"UPDATE runners SET scale_set_id = NULL"},
	"runners_size": {
		"UPDATE runners SET nano_cpus = 0",
		"UPDATE runners SET memory_bytes = 0",
		"UPDATE runners SET swap_bytes = -1"},
	"runners_provisioned": {
		"UPDATE runners SET provisioned_at = 1 WHERE id = 4",
		"UPDATE runners SET state = 'provisioned' WHERE id = 4",
		"UPDATE runners SET provisioned_at = 0 WHERE id = 2"},
	"runners_registered": {
		"UPDATE runners SET stop_due_at = 0 WHERE id = 2",
		"UPDATE runners SET stop_due_at = 1 WHERE id = 4",
		"UPDATE runners SET github_id = 0 WHERE id = 2",
		"UPDATE runners SET github_id = 1 WHERE id = 4",
		"UPDATE runners SET github_id = -1 WHERE id = 2",
		"UPDATE runners SET state = 'provisioned' WHERE id = 2",
		"UPDATE runners SET registered_at = 0, stop_due_at = 0, github_id = 0 WHERE id = 2",
		"UPDATE runners SET purpose = 'probe' WHERE id = 2",
		"UPDATE runners SET first_busy_at = 1 WHERE id = 4"},
	"runners_finished": {
		"UPDATE runners SET finished_at = 1 WHERE id = 2",
		"UPDATE runners SET finished_at = 0 WHERE id = 3",
		"UPDATE runners SET exit_code = 0 WHERE id = 2",
		"UPDATE runners SET stop_reason = 'scaled_down' WHERE id = 2"},
	"runners_removed": {
		"UPDATE runners SET removed_at = 0 WHERE id = 1",
		"UPDATE runners SET removed_at = 1 WHERE id = 2"},
	"runners_absent": {
		"UPDATE runners SET absent_from_assigned_jobs_since = 0 WHERE id = 3",
		"UPDATE runners SET absent_at_github_since = 0 WHERE id = 3",
		"UPDATE runners SET purpose = 'probe', provisioned_at = 1, absent_at_github_since = 0 WHERE id = 3"},
	"runners_gateway_error": {
		"UPDATE runners SET gateway_error = 'why' WHERE id = 2",
		"UPDATE runners SET gateway_error_since = 1 WHERE id = 2"},

	"cache_volumes_name":     {"UPDATE cache_volumes SET name = ''"},
	"cache_volumes_retiring": {"UPDATE cache_volumes SET retiring = 2"},
	"cache_volumes_size_bytes": {
		"UPDATE cache_volumes SET size_bytes = -1 WHERE measured_at <> 0",
		"UPDATE cache_volumes SET size_bytes = 1, measured_at = 0"},

	"loops_name": {"UPDATE loops SET name = ''"},
	"loops_error": {
		"UPDATE loops SET error = ''",
		"UPDATE loops SET error_since = 0"},
}

const (
	noStartFailures = "consecutive_start_failures = 0, start_failing_since = 0, start_retry_at = 0"
	noRunnerError   = "runner_error = '', runner_error_since = 0, runner_error_until = 0"
)

// retired ends a set of which only some of its troubles are over.
func retired(over ...string) string {
	return "UPDATE scale_sets SET state = 'retired', " + strings.Join(over, ", ") + " WHERE id = 1"
}

// noList and noObject give a column a text that is no JSON, and then a JSON of the other
// kind.
func noList(table, column string) []string   { return hasTexts(table, column, "half", "{}") }
func noObject(table, column string) []string { return hasTexts(table, column, "half", "[]") }

func hasTexts(table, column string, texts ...string) (changes []string) {
	for _, text := range texts {
		changes = append(changes, "UPDATE "+table+" SET "+column+" = '"+text+"'")
	}
	return changes
}

// TestEachRuleOfTheFormIsHeld by SQLite, whoever writes: a verb refuses first, and what
// gets past it ends its change here. A new rule says here what breaks it.
func TestEachRuleOfTheFormIsHeld(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	live(t, s)
	left := maps.Clone(brokenRules)
	for _, form := range forms() {
		for _, rule := range regexp.MustCompile(`CONSTRAINT (\w+)\s+CHECK`).FindAllStringSubmatch(form, -1) {
			name := rule[1]
			if len(brokenRules[name]) == 0 {
				t.Errorf("nothing is known to break the rule %s", name)
			}
			delete(left, name)
			for _, change := range brokenRules[name] {
				if _, err := s.db.Exec(change); err == nil || !strings.Contains(err.Error(), "CHECK constraint failed: "+name+" ") {
					t.Errorf("%s, by %s: %v", name, change, err)
				}
			}
		}
	}
	for name := range left {
		t.Errorf("the form has no rule %s", name)
	}
}
