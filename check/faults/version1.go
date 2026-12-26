// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	refusal = "internal/version1/version1.go"
	steps   = "internal/version1/steps.go"
	ordered = "TestTheHistoryIsSavedBeforeItIsPurged"
)

func init() { List = append(List, versionOne...) }

// versionOne is what would lose the state of 1.x or of version 2, or start beside it.
var versionOne = []Fault{
	{
		Name: "a look at the volume of 1.x leaves a file in it",
		File: refusal,
		Old:  "	found, err := has(dir, File)",
		New: `	if lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		lock.Close()
	}
	found, err := has(dir, File)`,
		Test: "TestAVolumeOfVersionOneIsLeftAsItIs/a_store",
	},
	{
		Name: "version 2 starts in a volume of 1.x whose store is empty",
		File: refusal,
		Old:  "	_, err := os.Lstat(filepath.Join(dir, name))\n",
		New: `	info, err := os.Lstat(filepath.Join(dir, name))
	if err == nil && info.Size() == 0 {
		return false, nil
	}
`,
		Test: "TestAVolumeOfVersionOneIsLeftAsItIs/an_empty_file",
	},
	{
		Name: "version 2 starts in a volume of 1.x whose store is a link",
		File: refusal,
		Old:  "os.Lstat(",
		New:  "os.Stat(",
		Test: "TestAVolumeOfVersionOneIsLeftAsItIs/a_link_to_nothing",
	},
	{
		Name: "a volume that cannot be looked at is taken for a new one",
		File: refusal,
		Old:  "errors.Is(err, fs.ErrNotExist)",
		New:  "err != nil",
		Test: "TestAFolderThatCannotBeReadIsNoNewOne",
	},
	{
		Name: "version 2 refuses its own volume",
		File: refusal,
		Old:  "has(dir, File)",
		New:  "has(dir, current)",
		Test: "TestAnyOtherVolumeIsAccepted/a_store_of_version_2",
	},
	{
		Name: "a configuration that is only wrong is said to be of 1.x",
		File: refusal,
		Old:  "apiVersion != APIVersion",
		New:  `apiVersion == "runpool.rhobuild.com/v2"`,
		Test: "TestAFileOfVersionOneIsRefused",
	},
	{
		Name: "a configuration of 1.x is not told from another",
		File: refusal,
		Old:  "apiVersion != APIVersion",
		New:  "true",
		Test: "TestAFileOfVersionOneIsRefused",
	},
	{
		Name: "the history of 1.x is deleted before it is saved",
		File: steps,
		Old:  "save, uninstall}",
		New:  "uninstall, save}",
		Test: ordered,
	},
	{
		Name: "the jobs of 1.x are waited for while it takes more",
		File: steps,
		Old:  "stop, wait",
		New:  "wait, stop",
		Test: ordered,
	},
	{
		Name: "Docker hides the volume of 1.x before it is removed",
		File: steps,
		Old:  "removeVolume, remap",
		New:  "remap, removeVolume",
		Test: ordered,
	},
	{
		Name: "whoever started 1.x on a volume of version 2 is told to remove it",
		File: refusal,
		Old:  "Steps(beside)",
		New:  "Steps(false)",
		Test: "TestAStoreOfVersionTwoIsNeverToldToGo/both_stores",
	},
	{
		Name: "whoever has a file of 1.x again is told to remove the volume of version 2",
		File: refusal,
		Old:  "r.Steps = []string{goOn}",
		New:  "_ = goOn",
		Test: "TestAStoreOfVersionTwoIsNeverToldToGo/the_file_alone",
	},
}
