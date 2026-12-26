// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	voiceCode = "test/skeleton/internal/controller/follow.go"
	noRunner  = "TestWhyNoRunnerStartsIsToldBeforeTheEnd/"
)

func init() { List = append(List, trialHelper...) }

// trialHelper is what would have the trial of version 2 hear another thing than the
// product's helper said, or try it beside a runner that it does not know.
var trialHelper = []Fault{
	{
		Name: "a job of the trial fills the journal of its controller",
		File: voiceCode,
		Old:  "Bytes: order.MaxHeard",
		New:  "Bytes: order.MaxHeard << 10",
		Test: "TestWhatAJobWritesHasLimits",
	},
	{
		Name: "a job speaks for the helper once the controller of the trial began again",
		File: "test/skeleton/internal/controller/controller.go",
		Old:  "time.Now(), true)",
		New:  "time.Now(), false)",
		Test: "TestAControllerThatBeginsAgain/goes_on_with_a_job_that_has_its_credential",
	},
	{
		Name: "why no runner started comes when nobody reads the journal any more",
		File: voiceCode,
		Old:  "time.After(lastTime)",
		New:  "time.After(0)",
		Test: noRunner + "its_log_comes_after_its_end",
	},
	{
		Name: "a log with no end holds the trial after its job",
		File: voiceCode,
		Old:  "time.After(lastTime)",
		New:  "time.After(time.Hour)",
		Test: noRunner + "its_log_has_no_end",
	},
	{
		Name: "what a capsule of the trial says after Docker came back is not heard",
		File: voiceCode,
		Old:  "engine.Gone(err) ||",
		New:  "err != nil ||",
		Test: "TestAnEngineThatGoesAwayDoesNotEndTheJob",
	},
	{
		Name: "the gateway of the trial is told a verb that it does not know",
		File: "test/skeleton/internal/controller/life.go",
		Old:  `"serve", ToolsPath`,
		New:  `"gateway", ToolsPath`,
		Test: "TestEachContainerHasTheFormOfItsPart",
	},
	{
		Name: "the helper does not know what stands for the runner, and kills it at a stop",
		File: "test/skeleton/internal/controller/life.go",
		Old:  "Runner: []string{job.StandInPath,",
		New:  `Runner: []string{"/runpool/stand-in",`,
		Test: "TestACapsuleIsToldAllOfItsImage",
	},
	{
		Name: "no line of the trial says why no runner started",
		File: "test/skeleton/internal/trial/answers.go",
		Old:  "event.Word.Word == order.Lacks || event.Word.Word == order.Failed",
		New:  "event.Word.Word == order.Lacks",
		Test: "TestWhyNoRunnerStartedIsTold/Docker_refused_its_file",
	},
}
