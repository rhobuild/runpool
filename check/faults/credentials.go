// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

func init() { List = append(List, credentials...) }

// credentials is what would show a secret, or let a runner be another one than
// the one that was tested.
var credentials = []Fault{
	{
		Name: "a secret file that anybody can read is used",
		File: "internal/credential/credential.go",
		Old: `	if err := checkSecretFileMetadata(path, info.Mode().Perm(), stat.Uid, uint32(os.Geteuid()), policy); err != nil {
		return nil, err
	}`,
		New:  "	_ = stat",
		Test: "TestTokenFileRefusesPermissiveModesByDefault",
	},
	{
		Name: "the credential of a runner goes to the log when its capsule refuses it",
		File: capsule,
		Old:  `fmt.Errorf("deliver credential: exited %d: %s", code, out)`,
		New:  `fmt.Errorf("deliver credential %s: exited %d: %s", spec.JITConfig.Reveal(), code, out)`,
		Test: "TestARefusedCredentialIsNotInTheError",
	},
	{
		Name: "the runners of a new scale set may update themselves",
		File: "internal/githubactions/client.go",
		Old: `		RunnerGroupID: existing.GroupID,
		RunnerSetting: scaleset.RunnerSetting{DisableUpdate: true},
`,
		New: `		RunnerGroupID: existing.GroupID,
`,
		Test: "TestARunnerMayNotUpdateItself/a_scale_set_that_is_made",
	},
	{
		Name: "the runners of a scale set that is found may update themselves",
		File: "internal/githubactions/client.go",
		Old:  "		if !existing.DisableUpdate {",
		New:  "		if false {",
		Test: "TestARunnerMayNotUpdateItself/a_scale_set_that_is_found",
	},
}
