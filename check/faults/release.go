// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	judgesReleases = "check/release.go"
	statesProofs   = "internal/ci/statement/statement.go"
	asksGitHub     = "internal/ci/statement/github.go"
	ofThisTree     = "TestAnImageOfAReleaseIsOfThisTree/"
	itsImages      = "TestTheSuitesJudgeTheImagesOfARelease/"
	refusedRelease = "TestAReleaseWithAnEngineMissingIsRefused/"
	lastOrNone     = "TestTheLastRunIsToldOrThereIsNone/"
)

func init() { List = append(List, releases...) }

// releases is what would let a release be published whose images no engine judged, or
// that says so of an engine that did not.
var releases = []Fault{
	{
		Name: "a release is proved with the capsule of the tree",
		File: judgesDocker,
		Old:  "starts, made = of.Capsule, t.released(",
		New:  "_, made = of.Capsule, t.released(",
		Test: itsImages + "a_release",
	},
	{
		Name: "a machine leaves a proof of what did not hold",
		File: judgesDocker,
		Old:  "	if v.code() == holds {\n		v.err = t.leave",
		New:  "	if v.err == nil {\n		v.err = t.leave",
		Test: "TestNoProofIsLeftOfWhatDidNotHold/a_fault_that_no_test_refuses",
	},
	{
		Name: "a machine proves a commit that nobody knows",
		File: judgesDocker,
		Old:  "of.Commit, v.err = t.commit(ctx); v.err != nil {",
		New:  "of.Commit, v.err = t.commit(ctx); false {",
		Test: "TestNoProofIsLeftOfWhatDidNotHold/a_tree_with_no_commit",
	},
	{
		Name: "half of a release is judged beside an image of the tree",
		File: judgesDocker,
		Old:  "err = of.Named()",
		New:  "_ = of.Named()",
		Test: "TestACallForAReleaseNamesItWhole",
	},
	{
		Name: "an image of a release is taken by its tag",
		File: "check/cell/release.go",
		Old:  "!byDigest.MatchString(image) {",
		New:  "_ = byDigest; image == \"\" {",
		Test: "TestACallForAReleaseNamesItWhole",
		In:   "check",
	},
	{
		Name: "a right release is refused where its commit was compiled before its tag",
		File: "check/build.go",
		Old:  `"GOPROXY=direct"`,
		New:  `"GOPROXY=off"`,
		Test: "TestAProgramHasTheTagOfItsCommit",
	},
	{
		Name: "a controller with a shell is published",
		File: judgesReleases,
		Old:  "range others {",
		New:  "range others[:0] {",
		Test: ofThisTree + "a_shell_is_in_the_one_of_the_controller",
	},
	{
		Name: "a controller of another version is published",
		File: judgesReleases,
		Old:  "if o.code != 0 {",
		New:  "if false {",
		Test: ofThisTree + "the_controller_is_of_another_version",
	},
	{
		Name: "a controller of another commit is published",
		File: judgesReleases,
		Old:  "is.Commit != of.Commit {",
		New:  "is.Commit == \"\" {",
		Test: ofThisTree + "the_controller_is_of_another_commit",
	},
	{
		Name: "a controller that starts another capsule is published",
		File: judgesReleases,
		Old:  "is.Capsule != of.Capsule {",
		New:  "is.Capsule == \"\" {",
		Test: ofThisTree + "the_controller_starts_another_capsule",
	},
	{
		Name: "a capsule with another supervisor is published",
		File: judgesReleases,
		Old:  "bytes.Equal(program, built) {",
		New:  "bytes.HasPrefix(program, built[:4]) {",
		Test: ofThisTree + "the_supervisor_is_another_one",
	},
	{
		Name: "an engine that left no proof is left out of the statement",
		File: statesProofs,
		Old:  "			wrong = append(wrong, err)\n",
		New:  "			continue\n",
		Test: refusedRelease + "an_engine_is_missing",
	},
	{
		Name: "an engine that judged another image proves the release",
		File: statesProofs,
		Old:  "proof.Release != of:",
		New:  "proof.Commit != of.Commit:",
		Test: refusedRelease + "one_judged_another_image",
	},
	{
		Name: "one engine proves the release in the place of two",
		File: statesProofs,
		Old:  "proof.Engine.Cell != machine:",
		New:  "false:",
		Test: refusedRelease + "one_is_there_twice",
	},
	{
		Name: "a release without a run against the real GitHub says that one passed",
		File: statesProofs,
		Old:  "GitHub: github}\n",
		New:  "GitHub: github}\n	if github.Real == nil {\n		statement.GitHub.Real = &Run{Conclusion: \"success\"}\n	}\n",
		Test: "TestTheStatementNamesTheGitHubItHad",
	},
	{
		Name: "a GitHub that refuses to answer has no run",
		File: asksGitHub,
		Old:  "response.StatusCode != http.StatusOK {",
		New:  "false {",
		Test: lastOrNone + "GitHub_refuses_each_time",
	},
	{
		Name: "an answer without a list of runs is one with none",
		File: asksGitHub,
		Old:  "case got.Runs == nil:",
		New:  "case false:",
		Test: lastOrNone + "an_answer_without_a_list",
	},
}
