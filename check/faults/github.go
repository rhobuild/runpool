// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	call      = "internal/githubactions/call.go"
	client    = "internal/githubactions/client.go"
	refusals  = "internal/githubactions/errors.go"
	transport = "internal/githubactions/transport.go"
)

func init() { List = append(List, github...) }

// github is what would make the program read a failure of GitHub as another one,
// or keep more of its answers than it may.
var github = []Fault{
	{
		Name: "a registration that is left is told as one that is gone",
		File: call,
		Old:  "		return ErrJobStillRunning",
		New:  "		return ErrRunnerNotFound",
		Test: "TestEachRefusalIsOneOfOurs/a_runner_with_a_job",
	},
	{
		Name: "a runner that still has a job is not known by the name that its service gives",
		File: call,
		Old:  `strings.HasSuffix(exception, "JobStillRunningException")`,
		New:  `exception == "JobStillRunningException"`,
		Test: "TestEachRefusalIsOneOfOurs/a_job,_by_its_whole_name",
	},
	{
		Name: "a failure of GitHub is told as no answer",
		File: call,
		Old:  "		return ErrFailed",
		New:  "		return ErrNoAnswer",
		Test: "TestEachRefusalIsOneOfOurs/a_failure_of_GitHub",
	},
	{
		Name: "a limit of GitHub is told as a credential that is refused",
		File: call,
		Old: `	case limited:
		return ErrLimited
`,
		Test: "TestEachRefusalIsOneOfOurs/a_limit_by_a_403",
	},
	{
		Name: "the pause until an hour that GitHub asks for is not told",
		File: call,
		Old:  "		e.RetryAfter = max(e.RetryAfter, limit.RetryAfter)",
		New:  "		_ = limit",
		Test: "TestEachRefusalIsOneOfOurs/a_limit_by_the_hour",
	},
	{
		Name: "a session that GitHub no longer serves is not told as lost",
		File: transport,
		Old:  "		c.renewed = true",
		New:  "		c.renewed = false",
		Test: "TestEachRefusalIsOneOfOurs/a_renewal_that_does_not_serve",
	},
	{
		Name: "a credential that ends during a renewal is told as a lost session",
		File: call,
		Old:  " && last.place != exchange && c.renewed",
		New:  " && c.renewed",
		Test: "TestACredentialThatEndsDuringARenewalIsRefused",
	},
	{
		Name: "a runner group that is not there is told as a bad answer",
		File: transport,
		Old:  "*list.Count == 0",
		New:  "*list.Count < 0",
		Test: "TestEachRefusalIsOneOfOurs/no_such_group",
	},
	{
		Name: "an answer that is cut is told as a bad one",
		File: transport,
		Old:  "		h.of.broken = err",
		New:  "		_ = h.of.broken",
		Test: "TestEachRefusalIsOneOfOurs/an_answer_that_is_cut",
	},
	{
		Name: "the rest of the program depends on an error of the client of GitHub",
		File: call,
		Old:  "	return none, c.failed(op, err)",
		New:  "	return none, errors.Join(c.failed(op, err), err)",
		Test: "TestNoErrorOfTheClientLeaves",
	},
	{
		Name: "a client that cannot be made gives the error of the client of GitHub",
		File: client,
		Old:  "		return nil, unmade(cfg.ConfigURL, err)",
		New:  "		return nil, err",
		Test: "TestNoErrorOfTheClientLeaves",
	},
	{
		Name: "the same failure is written again each time, with the id of its call",
		File: refusals,
		Old:  "		text += \": \" + e.Words",
		New:  "		text += \": \" + e.Words + e.Request",
		Test: "TestTheSameFailureHasTheSameWords",
	},
	{
		Name: "the log does not say which call of GitHub failed",
		File: refusals,
		Old:  "	if e.Request == \"\" {",
		New:  "	if true {",
		Test: "TestTheSameFailureHasTheSameWords",
	},
	{
		Name: "the page of an outage goes whole to the report",
		File: refusals,
		Old:  "text[:min(len(text), wordsLimit)]",
		New:  "text",
		Test: "TestAnOutageIsReportedInALine",
	},
	{
		Name: "an answer of any size is kept in the memory",
		File: transport,
		Old:  "http.MaxBytesReader(nil, resp.Body, limit)",
		New:  "http.MaxBytesReader(nil, resp.Body, limit<<10)",
		Test: "TestAnAnswerIsRefusedPastItsSize",
	},
	{
		Name: "the connections to GitHub stay open when the program is done with them",
		File: transport,
		Old:  "		next.CloseIdleConnections()",
		New:  "		_ = next",
		Test: "TestTheClientUsesTheTransportItIsGiven",
	},
	{
		Name: "a call that the program stopped is told as a failure of GitHub",
		File: call,
		Old:  "	if ended := ctx.Err(); ended != nil {",
		New:  "	if ended := ctx.Err(); ended != nil && false {",
		Test: "TestACallThatIsStoppedGivesTheErrorOfItsContext",
	},
}
