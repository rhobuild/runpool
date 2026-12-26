// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	inner      = "internal/helper/daemon.go"
	unanswered = "TestDockerIsNotWaitedForWithoutEnd"
	mayUse     = "TestWhoMayUseDockerIsReadAsTheKernelReadsIt"
)

// Each one would give a job a Docker that is not the one of its image, or leave
// whoever made the image without the reason why it has none.
func init() {
	List = append(
		List,
		Fault{
			Name: "Docker gets an option that an operator's own file may have too",
			File: inner,
			Old:  "exec.Command(program)",
			New:  `exec.Command(program, "--host", "unix://"+Socket)`,
			Test: "TestDockerIsStartedAsTheImageSaysIt",
		},
		Fault{
			Name: "Docker gets the variables of the helper and not those of the image",
			File: inner,
			Old:  "slices.Concat(o.Variables, ",
			New:  "slices.Concat(os.Environ(), ",
			Test: "TestDockerIsStartedAsTheImageSaysIt",
		},
		Fault{
			Name: "Docker does not find the programs of Runpool",
			File: inner,
			Old:  `[]string{"PATH=" + path}`,
			New:  "[]string(nil)",
			Test: "TestDockerIsStartedAsTheImageSaysIt",
		},
		Fault{
			Name: "a Docker that ends with 0 leaves its job without a word",
			File: inner,
			Old:  `cmp.Or(cmd.Wait(), errors.New("exit status 0"))`,
			New:  "cmd.Wait()",
			Test: "TestTheFallOfDockerIsHeard/with_0",
		},
		Fault{
			Name: "nobody reads what Docker refuses in its daemon.json",
			File: inner,
			Old:  `	if line := d.said.line(); line != "" {`,
			New:  `	if line := d.said.line(); false {`,
			Test: "TestWhatDockerRefusesIsNamed",
		},
		Fault{
			Name: "the log of a capsule has nothing of its Docker",
			File: inner,
			Old:  "io.MultiWriter(&d.said, log)",
			New:  "&d.said",
			Test: "TestWhatDockerRefusesIsNamed",
		},
		Fault{
			Name: "a program that Docker left hides that Docker fell",
			File: inner,
			Old:  "	cmd.WaitDelay = time.Second\n",
			Test: "TestTheFallOfDockerIsHeard/with_a_child_that_holds_its_pipe",
		},
		Fault{
			Name: "only the first who looks sees that Docker fell",
			File: inner,
			Old:  "		close(d.done)\n",
			New:  "		d.done <- struct{}{}\n",
			Test: "TestTheFallOfDockerIsHeard/in_silence",
		},
		Fault{
			Name: "a Docker that never answers holds its place without end",
			File: inner,
			Old:  "context.WithTimeoutCause(ctx, daemonTime, errNoTime)",
			New:  "context.WithCancel(ctx)",
			Test: unanswered + "/it_never_answers",
		},
		Fault{
			Name: "a capsule that is told to stop goes on waiting for its Docker",
			File: inner,
			Old:  "context.WithTimeoutCause(ctx, daemonTime, errNoTime)",
			New:  "context.WithTimeoutCause(context.Background(), daemonTime, errNoTime)",
			Test: unanswered + "/a_stop_comes_first",
		},
		Fault{
			Name: "a stop is not heard while Docker has its socket and does not answer",
			File: inner,
			Old:  "http.NewRequestWithContext(ctx, ",
			New:  "http.NewRequestWithContext(context.Background(), ",
			Test: "TestAStopIsHeardWhileDockerAnswersNothing",
		},
		Fault{
			Name: "a runner starts beside a Docker that says that it is not ready",
			File: inner,
			Old:  "	if answer.StatusCode != http.StatusOK {",
			New:  "	if false {",
			Test: "TestDockerIsReadyWhenItSaysSo",
		},
		Fault{
			Name: "all that Docker ever said stays in the memory of a helper",
			File: inner,
			Old:  "	l.text = slices.Delete(l.text, 0, max(0, len(l.text)-kept))\n",
			Test: "TestTheEndOfWhatDockerSaidIsKept",
		},
		Fault{
			Name: "the last line of Docker is read while Docker writes it",
			File: inner,
			Old:  "	defer l.mu.Unlock()\n	text := ",
			New:  "	l.mu.Unlock()\n	text := ",
			Test: "TestAStopIsHeardWhileDockerAnswersNothing",
		},
		Fault{
			Name: "a user that Docker's socket does not let in gets a job",
			File: inner,
			Old:  "		return mode&0o002 != 0, nil",
			New:  "		return true, nil",
			Test: mayUse,
		},
		Fault{
			Name: "a user of the group of Docker's socket gets no job",
			File: inner,
			Old:  "id.group == stat.Gid || slices.Contains(id.groups, stat.Gid)",
			New:  "id.group == stat.Gid",
			Test: mayUse + "/one_of_its_other_groups",
		},
	)
}
