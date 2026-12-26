// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	labelName  = "internal/labels/name.go"
	labelClash = "internal/labels/clash.go"
	noName     = "TestWhatIsNoNameOfRunpool"
)

func init() { List = append(List, labelNames...) }

// labelNames is what would let two profiles answer to one name, or close one
// that harms nobody.
var labelNames = []Fault{
	{
		Name: "a profile with a dot in its name is read as another one",
		File: labelName,
		Old:  "strings.LastIndex(s, separator)",
		New:  "strings.Index(s, separator)",
		Test: "TestANameIsReadBack",
	},
	{
		Name: "a scale set whose name came back in capitals is of nobody",
		File: labelName,
		Old:  "Architecture: Fold(architecture), Instance: Fold(instance)",
		New:  "Architecture: architecture, Instance: instance",
		Test: "TestTheCapitalsOfANameSayNothing",
	},
	{
		Name: "a number that no store gives is taken for one of a scale set",
		File: labelName,
		Old:  "Fold(n.String()) == Fold(name)",
		New:  "true",
		Test: noName + "/a_number_with_a_0_before_it",
	},
	{
		Name: "a scale set of somebody else gives its machine an architecture",
		File: labelName,
		Old:  "(n.Architecture == X64 || n.Architecture == ARM64)",
		New:  `n.Architecture != ""`,
		Test: noName + "/another_architecture",
	},
	{
		Name: "a scale set of somebody else is taken for one of an instance",
		File: labelName,
		Old:  ` && strings.Trim(n.Instance, "0123456789abcdef") == ""`,
		Test: noName + "/an_instance_of_other_letters",
	},
	{
		Name: "the log of a job does not say which profile it got",
		File: labelName,
		Old:  `fmt.Sprintf("%.50s-%.4s-%s", profile, instance, `,
		New:  `fmt.Sprintf("%.4s-%.50s-%s", instance, profile, `,
		Test: "TestARunnerIsNamedAfterItsProfile",
	},
	{
		Name: "a profile with a long name has a runner that GitHub may refuse",
		File: labelName,
		Old:  `fmt.Sprintf("%.50s-`,
		New:  `fmt.Sprintf("%s-`,
		Test: "TestTheNameOfARunnerIsNeverTooLong",
	},
	{
		Name: "a scale set gets a name that no other machine can read",
		File: scaleSets,
		Old:  "Architecture: n.Architecture, Instance: instance,",
		New:  `Architecture: "amd64", Instance: instance,`,
		Test: "TestAnotherMachineReadsWhoseASetIs",
	},
	{
		Name: "a scale set is made of what its name cannot say",
		File: scaleSets,
		Old:  "if read, _ := labels.ParseName(name.String()); read != name {",
		New:  "if false {",
		Test: "TestASetHasANameThatIsRead",
	},
	{
		Name: "a job that asks by a name gets either of two architectures",
		File: labelClash,
		Old:  "if other.Architecture != mine.Architecture {",
		New:  "if other.Architecture == \"\" {",
		Test: "TestANameThatAnotherSetHasIsTold/another_architecture",
	},
	{
		Name: "a second machine cannot share the jobs of the first",
		File: labelClash,
		Old:  "if other.Architecture != mine.Architecture {",
		New:  "if other.Instance != mine.Instance {",
		Test: "TestTwoMachinesMayHaveOneProfile",
	},
	{
		Name: "no other scale set is judged after a second machine with the profile",
		File: labelClash,
		Old: `OtherArchitecture})
			}
			continue`,
		New: `OtherArchitecture})
			}
			break`,
		Test: "TestEachSetOfAnAddressIsJudged",
	},
	{
		Name: "a job that asks by a name gets a profile that has it as a label",
		File: labelClash,
		Old:  "if other.Holds([]string{mine.Profile}) {",
		New:  "if other.Profile != \"\" && other.Holds([]string{mine.Profile}) {",
		Test: "TestANameThatAnotherSetHasIsTold/a_set_that_is_not_of_Runpool",
	},
	{
		Name: "a label that is the name of a profile elsewhere is told by one machine alone",
		File: labelClash,
		Old:  "if mine.Holds([]string{other.Profile}) {",
		New:  "if false {",
		Test: "TestNoListWithAProfilesNameGetsTwoProfiles",
	},
	{
		Name: "one label on two architectures closes a profile",
		File: labelClash,
		Old:  "if mine.Holds([]string{other.Profile}) {",
		New:  "if len(Alone([]Set{mine, other})) > 0 {",
		Test: "TestOneLabelOnTwoArchitecturesIsNoClash",
	},
	{
		Name: "a label cannot become the name of a profile while its former set serves",
		File: labelClash,
		Old:  `if other.Instance != "" && other.Instance == mine.Instance {`,
		New:  "if false {",
		Test: "TestAnInstanceDoesNotClashWithItself",
	},
	{
		Name: "before the first start no other scale set clashes",
		File: labelClash,
		Old:  `if other.Instance != "" && other.Instance == mine.Instance {`,
		New:  "if other.Instance == mine.Instance {",
		Test: "TestAnInstanceDoesNotClashWithItself",
	},
	{
		Name: "a label of two profiles is not told when they are of two architectures",
		File: labelMatch,
		Old:  " || other.Architecture != who[0].Architecture",
		Test: "TestANameOnTwoArchitecturesIsTold",
	},
	{
		Name: "a profile that two machines have is told as two",
		File: labelMatch,
		Old:  "return Fold(other.Profile) != Fold(who[0].Profile) || other",
		New:  "return other.Profile != who[0].Profile || other",
		Test: "TestALabelOfTwoProfilesIsTold",
	},
	{
		Name: "an architecture has the name that a workflow does not write",
		File: labelWords,
		Old:  "return X64",
		New:  `return "amd64"`,
		Test: "TestAnArchitectureHasOneName",
	},
	{
		Name: "a machine that is told by another name of its architecture has none",
		File: labelWords,
		Old:  "	case Architecture(architecture):",
		New:  "	case architecture:",
		Test: "TestAWordOfTheMachineIsTrue",
	},
}
