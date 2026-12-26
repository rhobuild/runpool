// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	comeback = "test/skeleton/internal/trial/comeback.go"
	stopped  = "test/skeleton/internal/trial/stopped.go"
	returned = "TestTheReturnOfTheControllerIsTold/"
	wholeWay = "TestAnAbsenceIsTriedWhole"
)

func init() { List = append(List, skeleton...) }

// skeleton is what would have the trial of version 2 tell of a restart policy
// what Docker did not do.
var skeleton = []Fault{
	{
		Name: "a controller that Docker starts late is told as one that stayed down",
		File: comeback,
		Old:  "time.Now().Before(limit)",
		New:  "limit.IsZero()",
		Test: returned + "it_is_started_late",
	},
	{
		Name: "a controller that Docker has still to end is told as one that came back",
		File: comeback,
		Old:  "runs && now.started.After(gone)",
		New:  "runs",
		Test: returned + "an_old_start_is_no_return",
	},
	{
		Name: "nobody starts a controller that stayed down, and its job has no end",
		File: comeback,
		Old:  `_, err := r.trial.Docker(ctx, "start", name)`,
		New:  "var err error",
		Test: returned + "it_stays_down",
	},
	{
		Name: "a controller with a dead socket waits for Docker until its time ends",
		File: comeback,
		Old:  `_, err = r.trial.Docker(ctx, "restart", name)`,
		New:  "",
		Test: returned + "its_socket_is_another_one",
	},
	{
		Name: "a socket that was made again is told as the machine's",
		File: comeback,
		Old:  "os.SameFile(ours, theirs)",
		New:  "ours.Mode() == theirs.Mode()",
		Test: "TestTheSocketOfAContainerIsComparedWithTheMachines/another_file",
	},
	{
		Name: "a link of the image leads to the machine's own socket",
		File: comeback,
		Old:  `inside.Stat(strings.TrimPrefix(path, "/"))`,
		New:  "os.Stat(root + path)",
		Test: "TestTheSocketOfAContainerIsComparedWithTheMachines/a_link_out_of_the_container",
	},
	{
		Name: "a container that is told as stopped by hand ran when Docker went away",
		File: stopped,
		Old:  `{"stop", "--timeout", "0", stopped(line, policy)},`,
		New:  "",
		Test: wholeWay,
	},
	{
		Name: "the two containers that are stopped by hand have the same policy",
		File: stopped,
		Old:  `"--restart", policy,`,
		New:  `"--restart", always,`,
		Test: wholeWay,
	},
	{
		Name: "the two containers of one way are there in the next",
		File: "test/skeleton/internal/trial/absences.go",
		Old:  "err = errors.Join(err, t.dropTwo(ctx, one.line))",
		New:  "",
		Test: wholeWay,
	},
	{
		Name: "the controller has another restart policy than its line says",
		File: "test/skeleton/internal/trial/run.go",
		Old:  `"--restart", policy,`,
		New:  `"--restart", unlessStopped,`,
		Test: wholeWay,
	},
}
