// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	runnerCode  = "internal/helper/runner.go"
	processCode = "internal/helper/processes.go"
	watcherCode = "internal/helper/watcher.go"

	waitsForCredential = "TestACapsuleDoesNotWaitForEver"
	worksAsImage       = "TestTheRunnerWorksAsTheImageSays"
	leftByRunner       = "TestAProgramThatTheRunnerLeftHoldsNoAnswer"
	unreadProcess      = "TestAProcessThatCannotBeReadHidesNoOther"
	failedLook         = "TestALookThatFailedSaysNothingOfTheJob"
	saysBusy           = "TestTheHelperSaysWhenAJobRuns"
	takesOrphans       = "TestTheEndOfAnOrphanIsTaken"
)

func init() { List = append(List, besideRunner...) }

// besideRunner is what would give a job another runner than the one of its image,
// tell its credential, or tell the controller something else than what it does.
var besideRunner = []Fault{
	{
		Name: "an error of the helper tells the credential",
		File: runnerCode,
		Old:  `%w", maxCredential, a.err)`,
		New:  `%w in %q", maxCredential, a.err, a.line)`,
		Test: "TestTheCredentialIsOneWholeLine/a_line_with_no_end",
	},
	{
		Name: "half a credential is given to a runner",
		File: runnerCode,
		Old:  "		if a.err != nil {\n",
		New:  "		if false {\n",
		Test: "TestTheCredentialIsOneWholeLine/a_line_with_no_end",
	},
	{
		Name: "an input with no end fills the memory of a capsule",
		File: runnerCode,
		Old:  "io.LimitReader(in, maxCredential)",
		New:  "in",
		Test: "TestTheCredentialIsOneWholeLine/a_line_that_is_too_long",
	},
	{
		Name: "a capsule that gets no credential holds its place without end",
		File: runnerCode,
		Old:  "context.WithTimeoutCause(ctx, patience, had(patience))",
		New:  "context.WithCancel(ctx)",
		Test: waitsForCredential + "/nobody_comes",
	},
	{
		Name: "a capsule that is told to stop goes on waiting for its credential",
		File: runnerCode,
		Old:  "context.WithTimeoutCause(ctx, patience, had(patience))",
		New:  "context.WithTimeoutCause(context.Background(), patience, had(patience))",
		Test: waitsForCredential + "/it_is_told_to_stop",
	},
	{
		Name: "a job begins though its Docker fell before",
		File: runnerCode,
		Old: `	case <-fell:
		return "", errors.New("no credential came before Docker ended")
`,
		Test: waitsForCredential + "/Docker_falls",
	},
	{
		Name: "the credential is among the arguments of a program",
		File: runnerCode,
		Old:  "	command.Stdout, command.Stderr = log, log\n",
		New: `	command.Stdout, command.Stderr = log, log
	command.Args = append(command.Args, secret)
`,
		Test: "TestTheCredentialGoesInItsVariableAlone",
	},
	{
		Name: "a job works as root and not as the user of its image",
		File: runnerCode,
		Old: `	command.Stdout, command.Stderr = log, log
	become(command, id)
`,
		New:  "	command.Stdout, command.Stderr = log, log\n",
		Test: worksAsImage + "/for_a_job",
	},
	{
		Name: "the program of an image is asked for its version as root",
		File: runnerCode,
		Old: `	command.WaitDelay = time.Second
	become(command, id)
`,
		New:  "	command.WaitDelay = time.Second\n",
		Test: worksAsImage + "/for_its_version",
	},
	{
		Name: "a runner has not the group of Docker's socket",
		File: "internal/helper/identity.go",
		Old:  ", Groups: id.groups",
		Test: worksAsImage + "/for_a_job",
	},
	{
		Name: "a runner that needs a variable of its image is said to have no version",
		File: runnerCode,
		Old: `	command.Env = append(environment(o, id), "ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT=")
`,
		New: `	command.Env = append(environment(order.Order{}, id), "ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT=")
`,
		Test: worksAsImage + "/for_its_version",
	},
	{
		Name: "a job has another home than the one that its image says",
		File: runnerCode,
		Old:  `or("HOME", id.home)`,
		New:  `"HOME=" + id.home`,
		Test: worksAsImage + "/for_a_job",
	},
	{
		Name: "a job of an image with no PATH finds no program",
		File: runnerCode,
		Old:  `		"PATH=" + imagePath(o.Variables), or(`,
		New:  "		or(",
		Test: worksAsImage + "/for_a_job",
	},
	{
		Name: "why a runner says no version is lost in its log",
		File: runnerCode,
		Old:  `append(environment(o, id), "ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT=")`,
		New:  "environment(o, id)",
		Test: "TestTheVersionIsAskedWithNoLogAroundIt",
	},
	{
		Name: "a stop ends run.sh and leaves the runner behind",
		File: runnerCode,
		Old:  `"RUNNER_MANUALLY_TRAP_SIG=1", `,
		Test: "TestARunnerIsAskedToPassOnAStop",
	},
	{
		Name: "a credential is spent on a run.sh that refuses the root of its image",
		File: runnerCode,
		Old:  `"RUNNER_ALLOW_RUNASROOT=1", `,
		Test: "TestARunnerWorksForAnImageOfRoot",
	},
	{
		Name: "a runner that says no version holds its place without end",
		File: runnerCode,
		Old:  "context.WithTimeoutCause(ctx, limit, had(limit))",
		New:  "context.WithCancel(ctx)",
		Test: "TestARunnerThatSaysNoVersionIsGivenUp/by_its_limit",
	},
	{
		Name: "a stop is not heard while the runner is asked for its version",
		File: runnerCode,
		Old:  "exec.CommandContext(ctx, o.Listener",
		New:  "exec.CommandContext(context.Background(), o.Listener",
		Test: "TestTheQuestionOfTheVersionEndsWithItsContext",
	},
	{
		Name: "a program that the runner left holds the answer",
		File: runnerCode,
		Old:  "	command.WaitDelay = time.Second\n",
		Test: leftByRunner,
	},
	{
		Name: "a runner that said its version is refused for a program that it left",
		File: runnerCode,
		Old:  "err == nil || errors.Is(err, exec.ErrWaitDelay)",
		New:  "err == nil",
		Test: leftByRunner,
	},
	{
		Name: "whoever made the image does not read why its runner does not start",
		File: runnerCode,
		Old:  "command.Stdout, command.Stderr = said, said",
		New:  "command.Stdout = said",
		Test: "TestTheVersionIsAskedWithNoLogAroundIt",
	},
	{
		Name: "a runner that writes its log is said to have no version",
		File: inner,
		Old:  "slices.Delete(l.text, 0, max(0, len(l.text)-kept))",
		New:  "l.text[:min(len(l.text), kept)]",
		Test: "TestTheVersionIsReadAfterALog",
	},
	{
		Name: "a runner that says more than is kept is ended by its own pipe",
		File: inner,
		Old:  "	return len(text), nil\n",
		New:  "	return min(len(text), kept), nil\n",
		Test: "TestTheVersionIsReadAfterALog",
	},
	{
		Name: "a process hides its state behind a name with a parenthesis",
		File: processCode,
		Old:  "strings.LastIndexByte(text, ')')",
		New:  "strings.IndexByte(text, ')')",
		Test: "TestAProcessIsReadWhateverItsName",
	},
	{
		Name: "one process that cannot be read hides the others",
		File: processCode,
		Old: `			failed = cmp.Or(failed, err)
			continue
`,
		New:  "			return nil, err\n",
		Test: unreadProcess,
	},
	{
		Name: "a process that cannot be read is passed over in silence",
		File: processCode,
		Old:  "errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH)",
		New:  "err != nil",
		Test: unreadProcess,
	},
	{
		Name: "a process that ended is told as one that cannot be read",
		File: processCode,
		Old:  "errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH)",
		New:  "false",
		Test: "TestAProcessThatEndsWhileItIsReadIsPassedOver",
	},
	{
		Name: "each process that ends while it is read is a line in the log of a capsule",
		File: processCode,
		Old:  " || errors.Is(err, syscall.ESRCH)",
		Test: "TestAProcessThatEndsWhileItIsReadIsPassedOver",
	},
	{
		Name: "a runner with a job is taken for idle as soon as a step runs",
		File: watcherCode,
		Old:  "works = works || one.name",
		New:  "works = one.name",
		Test: saysBusy,
	},
	{
		Name: "a runner with a job is taken for idle after a look that failed",
		File: watcherCode,
		Old:  "busy = works || busy && failed",
		New:  "busy = works",
		Test: failedLook + "/the_worker_cannot_be_read",
	},
	{
		Name: "a runner with no job is taken for busy after a look that failed",
		File: watcherCode,
		Old:  "busy = works || busy && failed",
		New:  "busy = works || failed",
		Test: failedLook + "/no_process_can_be_read",
	},
	{
		Name: "a look that fails fills the log of a capsule",
		File: watcherCode,
		Old:  "err != nil && !failed",
		New:  "err != nil",
		Test: failedLook + "/another_process_cannot_be_read",
	},
	{
		Name: "busy is said each second",
		File: watcherCode,
		Old:  "			said = time.Now()\n",
		Test: saysBusy,
	},
	{
		Name: "a controller that starts again never hears that a runner is busy",
		File: watcherCode,
		Old:  "said.IsZero() || time.Since(said) >= sayTime",
		New:  "said.IsZero()",
		Test: saysBusy,
	},
	{
		Name: "a job that ended is said to run",
		File: watcherCode,
		Old:  "one.name == WorkerName && one.state != zombie",
		New:  "one.name == WorkerName",
		Test: saysBusy,
	},
	{
		Name: "the helper goes on looking when its runner has ended",
		File: watcherCode,
		Old: `		case <-done:
			return
`,
		Test: saysBusy,
	},
	{
		Name: "the end of a runner is taken from whoever waits for it",
		File: watcherCode,
		Old:  " && !slices.Contains(w.own, one.pid)",
		Test: takesOrphans,
	},
	{
		Name: "the end of a process is taken from its parent",
		File: watcherCode,
		Old:  " && one.parent == w.self",
		Test: takesOrphans,
	},
	{
		Name: "a word that nobody takes is lost in silence",
		File: watcherCode,
		Old: `				log("say that a job runs: %v", err)
`,
		Test: "TestAWordThatNobodyTakesIsLogged",
	},
}
