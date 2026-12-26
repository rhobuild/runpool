// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	call      = "internal/githubactions/call.go"
	client    = "internal/githubactions/client.go"
	session   = "internal/githubactions/session.go"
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
	endless("a call that GitHub does not answer keeps the program for minutes",
		call, inherited, "how.limit", "TestACallEndsInItsTime/next,_no_answer"),
	{
		Name: "a poll that was cut, and that GitHub holds again, is told as no answer",
		File: session,
		Old:  "way{limit: twoPollsLimit}",
		New:  "way{limit: pollLimit}",
		Test: "TestTheClientOfTheProductPauses",
		In:   "internal/githubactions/simulator",
	},
	{
		Name: "a poll that goes on by a new connection has no time to be held",
		File: session,
		Old:  "way{limit: twoPollsLimit}",
		New:  "way{limit: pollLimit + callLimit}",
		Test: "TestARepairedPollMayBeHeld",
	},
	{
		Name: "a connection that died is used until each call has spent its time",
		File: client,
		Old:  "	httpClient := scaleset.NewHTTPClient(scaleset.HTTPClientConfig{})",
		New:  "	httpClient := scaleset.NewHTTPClient(scaleset.HTTPClientConfig{})\n	httpClient.Transport.(*http.Transport).HTTP2 = nil",
		Test: "TestADeadConnectionIsAnErrorInTime",
	},
	{
		Name: "a poll that GitHub holds is told as no answer",
		File: call,
		Old:  "context.WithTimeout(ctx, how.limit)",
		New:  "context.WithTimeout(ctx, callLimit)",
		Test: "TestALivePollOutlastsThePings",
	},
	{
		Name: "a silent GitHub is told as the end of who asked it",
		File: call,
		Old:  "	if ended := ctx.Err(); ended != nil {",
		New:  "	if ended := within.Err(); ended != nil {",
		Test: "TestACallEndsInItsTime/RemoveRunner,_no_answer",
	},
	{
		Name: "a call that waited for the token of another one is told as a bad answer",
		File: call,
		Old:  "		c.late()",
		New:  "		_ = c",
		Test: "TestACallThatWaitsForAnotherEndsInItsTime/nothing_was_asked",
	},
	{
		Name: "a call that waited for the token of another one is told as a refused credential",
		File: call,
		Old:  "c.last == nil || c.last.broken == nil",
		New:  "c.last == nil",
		Test: "TestACallThatWaitsForAnotherEndsInItsTime/a_token_had_ended",
	},
	{
		Name: "a call waits for as long as GitHub asks, and not for its own time",
		File: call,
		Old:  "context.WithTimeout(ctx, how.limit)",
		New:  "context.WithTimeout(ctx, 10*how.limit)",
		Test: "TestALimitIsToldAtOnce/a_long_one",
	},
	{
		Name: "GitHub is asked for a token again before the time that it gave",
		File: call,
		Old:  "		return scaleset.DefaultOnRateLimit(ctx, limit)",
		New:  "		return 0, true",
		Test: "TestALimitIsToldAtOnce/of_the_exchange",
	},
	{
		Name: "a failure of a moment is not asked again",
		File: call,
		Old:  "		return scaleset.DefaultShouldRetry(ctx, resp, err)",
		New:  "		return false, nil",
		Test: "TestWhatFailsForAMomentIsAskedAgain/Acknowledge,_a_failure",
	},
	{
		Name: "what GitHub may have made is asked for again",
		File: transport,
		Old:  "req.Method == c.how.once && a.place != exchange",
		New:  "false",
		Test: "TestWhatFailsForAMomentIsAskedAgain/acquire,_no_answer",
	},
	{
		Name: "a scale set is made twice when the first answer fails",
		File: client,
		Old:  `"create scale set %q", name), creating,`,
		New:  `"create scale set %q", name), repeating,`,
		Test: "TestWhatFailsForAMomentIsAskedAgain/EnsureScaleSet,_of_a_new_one,_a_failure",
	},
	{
		Name: "a runner is registered twice when the first answer fails",
		File: client,
		Old:  "c.runner(ctx, creating,",
		New:  "c.runner(ctx, repeating,",
		Test: "TestWhatFailsForAMomentIsAskedAgain/NewRunner,_a_failure",
	},
	{
		Name: "a failure of a moment costs a job its runner",
		File: client,
		Old:  "c.runner(ctx, repeating,",
		New:  "c.runner(ctx, creating,",
		Test: "TestWhatFailsForAMomentIsAskedAgain/GenerateJITConfig,_a_failure",
	},
	{
		Name: "a session is opened twice when the first answer fails",
		File: session,
		Old:  `"open a session", creating,`,
		New:  `"open a session", repeating,`,
		Test: "TestWhatFailsForAMomentIsAskedAgain/OpenSession,_a_failure",
	},
	{
		Name: "a failure of a moment in the exchange of the credential ends what creates",
		File: transport,
		Old:  "c.how.once && a.place != exchange",
		New:  "c.how.once",
		Test: "TestACallThatCreatesRepeatsTheRest/the_exchange_of_the_credential",
	},
	{
		Name: "a failure of a moment in the renewal of a session loses the offers",
		File: transport,
		Old:  "c.last, c.spent = a, req.Method",
		New:  "c.last, c.spent = a, c.spent || req.Method",
		Test: "TestACallThatCreatesRepeatsTheRest/a_renewal",
	},
	{
		Name: "an answer of GitHub that is not as expected ends the program",
		File: call,
		Old:  "		if fault := recover(); fault != nil {",
		New:  "		if fault := any(nil); fault != nil {",
		Test: "TestAPanicIsAnError",
	},
	{
		Name: "an answer that broke the client does not say of which request it is",
		File: call,
		Old:  "e.Status, e.Request = c.last.status, c.last.request",
		New:  "e.Status = c.last.status",
		Test: "TestAPanicIsAnError/in_an_answer",
	},
	{
		Name: "a runner has the name of its folder",
		File: client,
		Old:  "c.runner(ctx, creating, scaleSetID, name, workFolder)",
		New:  "c.runner(ctx, creating, scaleSetID, workFolder, name)",
		Test: "TestARunnerIsAskedForByItsNameAndFolder",
	},
	{
		Name: "a runner is started with no credential",
		File: client,
		Old:  ` || jit.EncodedJITConfig == ""`,
		New:  "",
		Test: "TestEachRefusalIsOneOfOurs/a_runner_with_no_credential",
	},
	{
		Name: "a scale set with no id is taken for one that serves",
		File: client,
		Old:  "set != nil && set.ID == 0",
		New:  "set != nil && set.ID < 0",
		Test: "TestEachRefusalIsOneOfOurs/a_new_set_with_no_id",
	},
	{
		Name: "a runner group with no id is taken for one that serves",
		File: client,
		Old:  "err == nil && group.ID == 0",
		New:  "err == nil && group.ID < 0",
		Test: "TestEachRefusalIsOneOfOurs/a_group_with_no_id",
	},
}
