// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	lifeCode    = "internal/helper/capsule.go"
	placeCode   = "internal/helper/place.go"
	helperEntry = "cmd/runpool-helper/main.go"

	notReady     = "TestACapsuleThatIsNotReadySaysWhy"
	noCredential = "TestACapsuleThatGetsNoCredentialEnds"
	saysGoodbye  = "TestARunnerSaysGoodbye"
	lastLook     = "TestNoRunnerStartsAfterTheLastLook"
)

func init() { List = append(List, wholeLife...) }

// wholeLife is what would lose a job between the order of a capsule and its end,
// or tell the controller another end than the one that it had.
var wholeLife = []Fault{
	{
		Name: "a capsule that starts no runner says why to its log alone",
		File: lifeCode,
		Old:  "order.Say(c.words, word)",
		New:  "order.Say(c.log, word)",
		Test: "TestACapsuleWithAWrongOrderSaysWhy/none",
	},
	{
		Name: "a capsule with a wrong order ends as one whose runner failed",
		File: lifeCode,
		Old: `		c.tell("%v", err)
	}
	return order.NoRunner
`,
		New: `		c.tell("%v", err)
	}
	return 1
`,
		Test: "TestACapsuleWithAWrongOrderSaysWhy/none",
	},
	{
		Name: "what an image lacks is told as a failure of the capsule",
		File: lifeCode,
		Old:  "if errors.As(why, &names) {",
		New:  "if errors.As(why, &names) && false {",
		Test: notReady + "/its_image_lacks_a_program",
	},
	{
		Name: "Docker starts in a cgroup that gives it no limit",
		File: placeCode,
		Old:  "delegate(p.cgroup, writeFile)",
		New:  "error(nil)",
		Test: notReady + "/its_cgroup_gives_no_limit",
	},
	{
		Name:   "a limit that the kernel refused is taken for given",
		File:   placeCode,
		Old:    "		_ = file.Close() // The first failure says more.\n		return err\n",
		New:    "		_ = err\n",
		Test:   "TestALimitThatWasNotWrittenIsAnError",
		System: "linux",
	},
	{
		Name: "a capsule with no way out takes a job",
		File: placeCode,
		Old:  "p.route(o.Gateway)",
		New:  "error(nil)",
		Test: notReady + "/it_has_no_way_out",
	},
	{
		Name: "a capsule asks another server of names than its gateway",
		File: placeCode,
		Old:  "resolve(p.names, o.Gateway)",
		New:  "error(nil)",
		Test: "TestTheLifeOfACapsule",
	},
	{
		Name: "a job may not write in its cache",
		File: placeCode,
		Old:  "p.chown(o.Cache, int(id.user), int(id.group))",
		New:  "error(nil)",
		Test: "TestTheCacheIsOfTheUserOfTheImage",
	},
	{
		Name: "a capsule says that it is ready and its Docker is not",
		File: lifeCode,
		Old:  "b.docker.answers(ctx, c.at.socket)",
		New:  "error(nil)",
		Test: notReady + "/its_Docker_refuses_its_file",
	},
	{
		Name: "a job begins and may not use its Docker",
		File: lifeCode,
		Old:  "	if !may {\n",
		New:  "	if !may && false {\n",
		Test: notReady + "/its_user_may_not_use_Docker",
	},
	{
		Name: "a runner that never says its version holds a capsule without end",
		File: lifeCode,
		Old:  "ask(ctx, versionTime, ",
		New:  "ask(ctx, 1000*versionTime, ",
		Test: "TestTheRunnerHasATimeToSayItsVersion",
	},
	{
		Name: "a capsule does not wait for its credential as long as its order says",
		File: lifeCode,
		Old:  "b.order.Patience()",
		New:  "versionTime",
		Test: "TestTheCredentialIsWaitedForAsLongAsTheOrderSays",
	},
	{
		Name: "a capsule that gets no credential ends as one whose runner failed",
		File: lifeCode,
		Old: `		c.tell("no runner started: %v", err)
		return order.NoRunner
`,
		New: `		c.tell("no runner started: %v", err)
		return 1
`,
		Test: noCredential + "/it_is_told_to_stop",
	},
	{
		Name: "a runner starts in a capsule that was told to stop",
		File: lifeCode,
		Old:  "		return context.Cause(ctx)\n",
		New:  "		return c.at.start(runner)\n",
		Test: lastLook + "/it_is_told_to_stop",
	},
	{
		Name: "a runner starts beside a Docker that fell",
		File: lifeCode,
		Old:  `		return docker.why("Docker ended", docker.err)` + "\n",
		New:  "		return c.at.start(runner)\n",
		Test: lastLook + "/its_Docker_fell",
	},
	{
		Name: "nobody looks for an end between the credential and the runner",
		File: lifeCode,
		Old:  "c.launch(ctx, b.docker, command)",
		New:  "c.at.start(command)",
		Test: "TestAnEndThatCameWithTheCredentialStartsNoRunner",
	},
	{
		Name: "what a job left behind holds its capsule",
		File: lifeCode,
		Old:  "runner(b.order, b.id, secret, c.log)",
		New:  "runner(b.order, b.id, secret, io.MultiWriter(c.log))",
		Test: "TestWhatTheRunnerLeftHoldsNoCapsule",
	},
	{
		Name: "a runner is told to stop again and again while it says goodbye",
		File: lifeCode,
		Old:  "			stop = nil\n",
		New:  "			_ = stop\n",
		Test: saysGoodbye,
	},
	{
		Name: "a capsule that is told to stop leaves its runner with no goodbye",
		File: lifeCode,
		Old: `				c.tell("ask the runner to end: %v", err)
			}
`,
		New: `				c.tell("ask the runner to end: %v", err)
			}
			return 0
`,
		Test: saysGoodbye,
	},
	{
		Name: "a runner that started as its capsule was told to stop works on",
		File: lifeCode,
		Old:  "stop, fell := ctx.Done(), docker.done",
		New:  "stop, fell := context.Background().Done(), docker.done",
		Test: "TestARunnerThatStartedAfterAStopIsStopped",
	},
	{
		Name: "a stop that comes before the listener of a runner is lost",
		File: watcherCode,
		Old:  "	return syscall.SIGKILL\n",
		New:  "	return syscall.SIGTERM\n",
		Test: "TestARunnerThatStartedAfterAStopIsStopped",
	},
	{
		Name: "a runner that has a job is killed",
		File: watcherCode,
		Old:  "	if there {\n",
		New:  "	if there && false {\n",
		Test: saysGoodbye,
	},
	{
		Name: "a listener that could not be read is taken for none",
		File: watcherCode,
		Old:  "there := err != nil",
		New:  "there := err != nil && false",
		Test: "TestARunnerSaysGoodbyeOnceItsListenerIsThere",
	},
	{
		Name: "nobody takes the orphans of a runner that says goodbye",
		File: lifeCode,
		Old:  "			stop = nil\n",
		New: `			stop = nil
			close(done)
			done = make(chan struct{})
`,
		Test: saysGoodbye,
	},
	{
		Name: "a capsule waits for its Docker when the job is over",
		File: lifeCode,
		Old:  "			looks.Wait() // It may be saying a word.\n",
		New:  "			looks.Wait()\n			<-docker.done\n",
		Test: "TestTheEndOfTheRunnerIsTheEnd",
	},
	{
		Name: "a capsule ends in the middle of its last word",
		File: lifeCode,
		Old:  "			looks.Wait() // It may be saying a word.\n",
		New:  "",
		Test: "TestACapsuleSaysItsLastWordWhole",
	},
	{
		Name: "the fall of its Docker ends a job",
		File: lifeCode,
		Old: `			c.tell("%v", docker.why("Docker ended before the job did", docker.err))
`,
		New: `			c.tell("%v", docker.why("Docker ended before the job did", docker.err))
			return 1
`,
		Test: "TestTheFallOfDockerEndsNoJob",
	},
	{
		Name: "the end of a runner is taken before whoever waits for it",
		File: lifeCode,
		Old:  "own: []int{runner, docker}",
		New:  "own: []int{docker}",
		Test: "TestTheProcessesOfTheHelperAreNoOrphans",
	},
	{
		Name: "a runner that a signal ended has a code that no shell gives",
		File: lifeCode,
		Old:  "ok && status.Signaled()",
		New:  "ok && status.Stopped()",
		Test: "TestTheEndOfAProcessIsToldAsAShellTellsIt",
	},
	{
		Name: "a runner says with its code that none started",
		File: lifeCode,
		Old:  "!errors.As(how, &exit) || exit.ExitCode() == order.NoRunner",
		New:  "!errors.As(how, &exit)",
		Test: "TestTheCodeOfNoRunnerIsNeverARunners",
	},
	{
		Name: "the helper obeys the variables of the image",
		File: "internal/helper/environment.go",
		Old:  "if len(environment) == 0 {",
		New:  "if len(environment) == 0 || again != nil {",
		Test: "TestTheHelperStartsAgainWithNoVariable",
	},
	{
		Name: "the program of the helper keeps the variables that it was given",
		File: helperEntry,
		Old:  "WithoutEnvironment(os.Environ(), again)",
		New:  "WithoutEnvironment(nil, again)",
		Test: "TestNoCapsuleLivesWithTheVariablesOfItsImage",
	},
	{
		Name: "a capsule does not hear that it is told to stop",
		File: helperEntry,
		Old:  "syscall.SIGTERM, syscall.SIGINT",
		New:  "syscall.SIGINT",
		Test: "TestAStopReachesTheCapsule",
	},
	{
		Name: "a release has no helper",
		File: "build/main.go",
		Old:  `if goos == "linux" {`,
		New:  `if goos == "none" {`,
		Test: "TestTheHelperIsBuiltForLinuxAlone",
	},
}
