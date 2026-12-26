// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	cellNames     = "check/cell/cell.go"
	cellFacts     = "check/cell/facts.go"
	cellProgram   = "check/cell/install/main.go"
	cellMachine   = "check/cell/install/machine.go"
	cellEngine    = "check/cell/install/engine.go"
	storeSaid     = "TestTheStoreIsWhatTheEngineSays"
	isolationSaid = "TestTheIsolationIsWhatTheEngineSays"
	exactEngine   = "TestTheEngineIsInstalledByItsExactVersion"
	onlyOutside   = "TestOnlyWhatComesFromOutsideIsTriedAgain"
	engineSaysWhy = "TestAnEngineThatDoesNotStartSaysWhy"
)

func init() { List = append(List, engines...) }

// engines is what would let a check pass on another engine than the one that it
// names, or change a computer that is not GitHub's.
var engines = []Fault{
	{
		Name: "a check passes on an engine that keeps its images another way",
		File: cellNames,
		Old:  "		{\"image store\", c.Store, is.Store},\n",
		New:  "",
		Test: "TestAMachineThatIsAnotherIsTold",
	},
	{
		Name: "a part of a name is taken for the whole of it",
		File: cellNames,
		Old:  "return c.String() == name",
		New:  "return strings.HasPrefix(c.String(), name)",
		Test: "TestANameIsOfOneMachine",
	},
	{
		Name: "any driver that is not overlay2 is taken for the store of containerd",
		File: cellFacts,
		Old:  `driver == "overlayfs" && slices.Contains`,
		New:  `driver != "" || slices.Contains`,
		Test: storeSaid,
	},
	{
		Name: "an engine that puts its containers under other users is taken for one that does not",
		File: cellFacts,
		Old:  `			found = "userns"`,
		New:  `			found = "none"`,
		Test: isolationSaid,
	},
	{
		Name: "an engine that is not root is taken for one that is",
		File: cellFacts,
		Old:  `			return "", errors.New("the engine does not run as root, and no name has a word for that")`,
		New:  `			continue`,
		Test: isolationSaid,
	},
	{
		Name: "the error that the engine answered with is not told",
		File: cellFacts,
		Old:  "if len(info.ServerErrors) > 0 {",
		New:  "if len(info.ServerErrors) > 1 {",
		Test: "TestTheFactsAreThoseOfTheEngine",
	},
	{
		Name: "why an engine does not answer is told as something else",
		File: cellFacts,
		Old:  "		if err != nil {\n			return Facts{}, err\n		}\n		if err := json",
		New:  "		if err != nil && len(text) == 0 {\n			return Facts{}, err\n		}\n		if err := json",
		Test: "TestTheFactsAreThoseOfTheEngine",
	},
	{
		Name: "a check passes on a machine that is not the one of its name",
		File: cellProgram,
		Old:  "		return differs\n",
		New:  "		return agrees\n",
		Test: "TestAnEngineThatIsNotTheOneOfItsNameFails",
	},
	{
		Name: "an installation that hangs keeps its machine until GitHub takes it away",
		File: cellProgram,
		Old:  `context.WithTimeoutCause(ctx, callLimit, fmt.Errorf("the limit of %s ended", callLimit))`,
		New:  "context.WithCancel(ctx)",
		Test: "TestACallThatHangsEndsByItsLimit",
	},
	{
		Name: "the Docker of a machine that is not GitHub's is replaced",
		File: cellMachine,
		Old:  ` || m.variable("RUNNER_ENVIRONMENT") != "github-hosted"`,
		New:  "",
		Test: "TestOnlyAMachineOfGitHubIsChanged",
	},
	{
		Name: "what a program says when it fails is not in the log",
		File: cellMachine,
		Old:  "command.Stdout, command.Stderr = out, log",
		New:  "command.Stdout, command.Stderr = out, nil",
		Test: "TestAProgramThatFailsIsNamed",
	},
	{
		Name: "apt trusts any key that comes from the address of Docker's",
		File: cellEngine,
		Old:  "hex.EncodeToString(got[:]) != sum",
		New:  "hex.EncodeToString(got[:]) == \"\"",
		Test: "TestAnotherKeyIsRefused",
	},
	{
		Name: "a key that never ends is read until the try does",
		File: cellEngine,
		Old:  "io.LimitReader(answer.Body, maxKey)",
		New:  "answer.Body",
		Test: "TestAnotherKeyIsRefused",
	},
	{
		Name: "the machine gets whatever containerd is the newest",
		File: cellEngine,
		Old:  `"containerd.io=" + containerd + build`,
		New:  `"containerd.io"`,
		Test: exactEngine,
	},
	{
		Name: "the engine brings programs whose version nobody named",
		File: cellEngine,
		Old:  `"--no-install-recommends", `,
		New:  "",
		Test: exactEngine,
	},
	{
		Name: "an engine older than the one of the machine is not installed",
		File: cellEngine,
		Old:  `"--allow-downgrades", `,
		New:  "",
		Test: exactEngine,
	},
	{
		Name: "an engine starts on what a newer one wrote",
		File: cellEngine,
		Old:  "		\"data-root\": \"/var/lib/docker-cell\",\n",
		New:  "",
		Test: exactEngine,
	},
	{
		Name: "what fails for a reason of the machine is tried again",
		File: cellEngine,
		Old:  `if err := m.do(ctx, "apt-get", apt("--no-download", packages)...); err != nil {`,
		New:  `if err := again.Do(ctx, tell, func(ctx context.Context) error { return m.do(ctx, "apt-get", apt("--no-download", packages)...) }); err != nil {`,
		Test: onlyOutside,
	},
	{
		Name: "a download that failed once fails the check",
		File: cellEngine,
		Old:  "err = again.Do(ctx, tell, func(ctx context.Context) error {",
		New:  "err = func(_, _ any, once func(context.Context) error) error { return once(ctx) }(again.Do, tell, func(ctx context.Context) error {",
		Test: onlyOutside,
	},
	{
		Name: "the packages are looked for in the lists that the machine was made with",
		File: cellEngine,
		Old:  `updated := m.do(ctx, "apt-get", "--quiet", "update")`,
		New:  "var updated error",
		Test: exactEngine,
	},
	{
		Name: "a mirror that is away fails a check whose packages were brought",
		File: cellEngine,
		Old:  "		return errors.Join(updated, err)\n	}\n	return nil\n",
		New:  "		return errors.Join(updated, err)\n	}\n	return updated\n",
		Test: onlyOutside,
	},
	{
		Name: "a mirror that is away is told as a version that does not exist",
		File: cellEngine,
		Old:  "		return errors.Join(updated, err)\n",
		New:  "		_ = updated\n		return err\n",
		Test: "TestAnUpdateThatFailedIsToldWithItsDownload",
	},
	{
		Name: "a mirror that hangs leaves no time for a second try",
		File: cellEngine,
		Old:  `context.WithTimeoutCause(ctx, tryLimit, fmt.Errorf("the limit of %s ended", tryLimit))`,
		New:  "context.WithCancel(ctx)",
		Test: "TestADownloadThatHangsIsTriedAgain",
	},
	{
		Name: "the check judges an engine that did not start",
		File: cellEngine,
		Old:  "	return m.restart(ctx)\n",
		New:  "	_ = m.restart(ctx)\n	return nil\n",
		Test: onlyOutside,
	},
	{
		Name: "the reason why an engine did not start goes with its machine",
		File: cellEngine,
		Old:  `m.do(ctx, "journalctl"`,
		New:  `m.do(limited, "journalctl"`,
		Test: engineSaysWhy + "/it_hangs",
	},
	{
		Name: "an engine that never is ready keeps the check waiting",
		File: cellEngine,
		Old:  `context.WithTimeoutCause(ctx, startLimit, fmt.Errorf("it is not ready after %s", startLimit))`,
		New:  "context.WithCancel(ctx)",
		Test: engineSaysWhy + "/it_hangs",
	},
}
