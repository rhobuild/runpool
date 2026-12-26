// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

func init() { List = append(List, removal...) }

// removal is what would take away what is not this instance's, or forget what it
// left behind.
var removal = []Fault{
	{
		Name: "uninstall takes any word for its confirmation",
		File: cleanup,
		Old:  "if !dryRun && confirm != snap.InstanceID {",
		New:  "if false {",
		Test: "TestUninstallRefusesAWrongConfirmationFirst",
	},
	{
		Name: "uninstall forgets the scale sets that stay at GitHub",
		File: cleanup,
		Old:  `return fmt.Errorf("delete scale sets (local resources are removed; retry uninstall to finish): %w", err)`,
		New:  `fmt.Fprintf(streams.Out, "delete scale sets: %v\n", err)`,
		Test: "TestUninstallForgetsNothingThatStaysAtGitHub",
	},
	{
		Name: "uninstall deletes a scale set that somebody else made with the same name",
		File: cleanup,
		Old:  "		delete, note, err := scaleSetVerdict(gb, int64(remote.ID), found)",
		New: `		_ = remote
		delete, note, err := scaleSetVerdict(gb, gb.ScaleSetID, found)`,
		Test: "TestUninstallForgetsNothingThatStaysAtGitHub",
	},
	{
		Name: "cleanup takes the capsule of a job that runs",
		File: cleanup,
		Old:  "			keep[l.ID] = true\n",
		Test: "TestCleanupTakesWhatNoJobUses",
	},
	{
		Name: "cleanup removes with nobody telling it to",
		File: cleanup,
		Old: `	if !apply {
		fmt.Fprintln(streams.Out, "\nre-run`,
		New: `	if false {
		fmt.Fprintln(streams.Out, "\nre-run`,
		Test: "TestCleanupTakesWhatNoJobUses",
	},
	{
		Name: "the end of a job removes an object of another job",
		File: docker,
		Old:  "own.Instance != instanceID || own.Lease != leaseID",
		New:  "own.Instance != instanceID",
		Test: "TestOnlyTheObjectOfItsLeaseIsRemoved/of_another_lease",
	},
	{
		Name: "an instance takes the objects of another one for its own",
		File: docker,
		Old:  `		filters = filters.Add("label", key+"="+value)`,
		New: `		if value == string(instanceID) {
			continue
		}
		filters = filters.Add("label", key+"="+value)`,
		Test: "TestAnInstanceListsWhatIsItsOwn",
	},
	{
		Name: "a job gets a cache volume that somebody else made",
		File: "internal/engine/docker/volume.go",
		Old:  "if got[k] != want {",
		New:  "if false {",
		Test: "TestAVolumeOfAnotherOwnerIsNotUsed",
	},
}
