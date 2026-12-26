// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	adapterContainers = "internal/engine/docker/containers.go"
	adapterCreate     = "internal/engine/docker/create.go"
	adapterJobNetwork = "internal/engine/docker/jobnetwork.go"
	adapterStreams    = "internal/engine/docker/streams.go"

	askedWhole   = "TestEachContainerIsAskedForWhole/"
	notItsOwn    = "TestNoContainerIsMadeOnWhatIsNotItsOwn/"
	startedOnce  = "TestAContainerStartsOnce/"
	closedByForm = "TestTheNetworkOfAJobIsClosed"
	notClosed    = "TestANetworkThatIsNotClosedHoldsNoGateway/"
	endsAsItself = "TestTheEndOfAContainerIsItsOwn/"
	givenUp      = "TestAnInputThatNobodyTakesIsGivenUp/"
	gatewayAlone = "TestOnlyAGatewayRunsAProgram"
)

func init() { List = append(List, jobs...) }

// jobs is what would let Docker make a container of a job with less around it than
// was asked, tell an end that did not come, or keep whoever asks waiting.
var jobs = []Fault{
	{
		Name: "a capsule is made on the way out of the machine",
		File: adapterCreate,
		Old:  "on.Owner != c.NetworkOwner()",
		New:  "on.Owner.Instance != c.Owner.Instance",
		Test: notItsOwn + "its_network_is_the_way_out",
	},
	{
		Name: "a job is put on the network of another",
		File: adapterCreate,
		Old:  "on.Owner != c.NetworkOwner()",
		New:  "on.Owner.Part != engine.PartNetwork",
		Test: notItsOwn + "its_network_is_of_another_runner",
	},
	{
		Name: "a volume that is not there is left to Docker to make",
		File: adapterCreate,
		Old:  `		if name == "" {`,
		New:  "		if true {",
		Test: notItsOwn + "its_volume_is_not_there",
	},
	{
		Name: "a limit that the kernel lacks is lost in silence",
		File: adapterCreate,
		Old:  "len(made.Warnings) > 0",
		New:  "len(made.Warnings) > 1",
		Test: notItsOwn + "the_kernel_has_no_such_limit",
	},
	{
		Name: "a parent is left out where nobody knows how to write it",
		File: adapterCreate,
		Old:  `	case "cgroupfs":`,
		New:  `	case "cgroupfs", "none":`,
		Test: notItsOwn + "nobody_knows_how_to_write_its_parent",
	},
	{
		Name: "a parent is written as another machine wants it",
		File: adapterCreate,
		Old:  `return name + ".slice", nil`,
		New:  `return "/" + name, nil`,
		Test: "TestAParentIsNamedAsTheMachineWantsIt",
	},
	{
		Name: "a container starts as the user of its image",
		File: adapterCreate,
		Old:  `User: "0:0", `,
		New:  "",
		Test: askedWhole + "a_proof",
	},
	{
		Name: "the health check of an image runs in a job",
		File: adapterCreate,
		Old:  `Test: []string{"NONE"}`,
		New:  "Test: nil",
		Test: askedWhole + "a_capsule",
	},
	{
		Name: "part of a second to stop is lost",
		File: adapterCreate,
		Old:  "c.Limits.Stop + time.Second - 1",
		New:  "c.Limits.Stop",
		Test: askedWhole + "a_proof",
	},
	{
		Name: "a job sees the cgroups of the machine where the daemon says so",
		File: adapterCreate,
		Old:  " CgroupnsMode: container.CgroupnsModePrivate,",
		New:  "",
		Test: askedWhole + "a_capsule",
	},
	{
		Name: "the log of a container takes more than its limit",
		File: adapterCreate,
		Old:  "(limit+1)/2",
		New:  "limit",
		Test: askedWhole + "a_proof",
	},
	{
		Name: "a log takes the options that the daemon has",
		File: adapterCreate,
		Old:  "	if itsKind == kind {",
		New:  "	if itsKind == kind && limit == 0 {",
		Test: "TestALogIsNotOfTheKindOfTheDaemon",
	},
	{
		Name: "a program of Docker comes first where the daemon says so",
		File: adapterCreate,
		Old:  ", Init: new(false),",
		New:  ",",
		Test: askedWhole + "a_capsule",
	},
	{
		Name: "no step of a job has sudo where the daemon says so",
		File: adapterCreate,
		Old:  `true, []string{"no-new-privileges=false"}`,
		New:  "true, nil",
		Test: askedWhole + "a_capsule",
	},
	{
		Name: "a container has as many processes as it wants",
		File: adapterCreate,
		Old:  " PidsLimit: &c.Limits.Processes,",
		New:  "",
		Test: askedWhole + "a_capsule",
	},
	{
		Name: "a container has the swap that Docker gives by itself",
		File: adapterCreate,
		Old:  ", MemorySwap: c.Limits.Memory + c.Limits.Swap,",
		New:  ",",
		Test: askedWhole + "a_proof",
	},
	{
		Name: "a gateway keeps the rights that Docker gives by itself",
		File: adapterCreate,
		Old:  `[]string{"ALL"}, `,
		New:  "nil, ",
		Test: askedWhole + "a_gateway",
	},
	{
		Name: "the volume that goes with a container is of nobody",
		File: adapterCreate,
		Old:  "&mount.VolumeOptions{Labels: work.Labels()}",
		New:  "&mount.VolumeOptions{Labels: map[bool]map[string]string{true: work.Labels()}[false]}",
		Test: askedWhole + "a_capsule",
	},
	{
		Name: "files are copied into a container that ended",
		File: adapterContainers,
		Old:  "err == nil && !found.State.Started.IsZero()",
		New:  "err == nil && found.State.Running",
		Test: "TestNothingIsCopiedAfterTheStart/it_ended",
	},
	{
		Name: "whoever writes a tar that is refused waits for ever",
		File: adapterContainers,
		Old:  "		defer open.Close()",
		New:  "		_ = open",
		Test: "TestNothingIsCopiedAfterTheStart/it_runs",
	},
	{
		Name: "a copy goes on after its context while nobody writes the tar",
		File: adapterContainers,
		Old:  "	defer context.AfterFunc(ctx, func() { files.Close() })()",
		New:  "",
		Test: "TestACopyEndsWithItsContext",
	},
	{
		Name: "a tar that cannot be read is told as a Docker that is away",
		File: adapterContainers,
		Old:  "			err = unread{err}",
		New:  "			_ = unread{err}",
		Test: "TestATarThatCannotBeReadIsNoDockerThatIsAway",
	},
	{
		Name: "a container that ended starts again",
		File: adapterContainers,
		Old:  "	case !found.State.Started.IsZero():",
		New:  "	case !found.State.Started.IsZero() && found.State.Ended.IsZero():",
		Test: startedOnce + "it_ended",
	},
	{
		Name: "to start a container that runs is an error",
		File: adapterContainers,
		Old:  "	case found.State.Running:",
		New:  "	case found.State.Running && found.State.OutOfMemory:",
		Test: startedOnce + "it_runs",
	},
	{
		Name: "a Docker that stops is told as the end of its containers",
		File: adapterContainers,
		Old:  "err == nil && state.Running",
		New:  "err == nil && state.Running && state.OutOfMemory",
		Test: endsAsItself + "Output,_and_it_runs",
	},
	{
		Name: "a wait that Docker did not answer has an error of no kind",
		File: adapterContainers,
		Old:  "errors.Is(err, io.EOF)",
		New:  "errors.Is(err, io.ErrNoProgress)",
		Test: endsAsItself + "Wait,_and_Docker_says_nothing",
	},
	{
		Name: "a wait for a container that ended waits for ever",
		File: adapterContainers,
		Old:  "container.WaitConditionNotRunning",
		New:  "container.WaitConditionNextExit",
		Test: "TestAWaitIsAlsoForOneThatEnded",
	},
	{
		Name: "a container that is paused is told as a name that is taken",
		File: adapterContainers,
		Old:  `"stop the container %s: %w", engine.ShortID(id), ofObject(ctx, err)`,
		New:  `"stop the container %s: %w", engine.ShortID(id), ofDocker(ctx, err)`,
		Test: "TestHowAContainerIsIsNoNameThatIsTaken/Stop",
	},
	{
		Name: "a connection that Docker does not take is an error of no kind",
		File: adapterErrors,
		Old:  "errors.As(err, new(*net.OpError))",
		New:  "errors.As(err, new(*net.DNSError))",
		Test: "TestEachStepOfACallMayFail/Run,_and_Docker_is_not_there",
	},
	{
		Name: "the network of a job has a way to the machine",
		File: adapterJobNetwork,
		Old:  "Driver: lone, Internal: true,",
		New:  "Driver: lone,",
		Test: closedByForm,
	},
	{
		Name: "the network of a job has IPv6 where the daemon says so",
		File: adapterJobNetwork,
		Old:  "EnableIPv6: &no,",
		New:  "EnableIPv6: map[bool]*bool{true: &no}[false],",
		Test: closedByForm,
	},
	{
		Name: "a job hangs from the interface that the daemon names",
		File: adapterJobNetwork,
		Old:  `	case one.Options[from] != "":`,
		New:  `	case one.Options[from] != "" && !one.Internal:`,
		Test: notClosed + `interface_"eth0"`,
	},
	{
		Name: "a job is on a network of another kind",
		File: adapterJobNetwork,
		Old:  "	case one.Driver != lone:",
		New:  "	case one.Driver != lone && !one.Internal:",
		Test: notClosed + `driver_"bridge"`,
	},
	{
		Name: "a gateway leaves by the uplink of another instance",
		File: adapterJobNetwork,
		Old:  "out.Owner != (engine.Owner{Instance: gateway.Owner.Instance, Part: engine.PartUplink})",
		New:  "out.Owner.Part != engine.PartUplink",
		Test: "TestAGatewayLeavesByItsOwnUplinkAlone/it_is_of_another",
	},
	{
		Name: "a gateway that ended is given for the way out of a job",
		File: adapterJobNetwork,
		Old:  "!found.State.Running || ",
		New:  "",
		Test: "TestAGatewayWithNoAddressIsAnError/it_ended",
	},
	{
		Name: "a network with no range is told as one with IPv6",
		File: adapterJobNetwork,
		Old:  `return "has no IPv4 range"`,
		New:  `return "has IPv6"`,
		Test: notClosed + "no_IPv4_range",
	},
	{
		Name: "an input that Docker does not take waits as long as its caller",
		File: adapterStreams,
		Old:  "context.WithTimeout(ctx, inputTime)",
		New:  "context.WithCancel(ctx)",
		Test: givenUp + "nobody_answers",
	},
	{
		Name: "an input that nobody reads waits for ever",
		File: adapterStreams,
		Old:  "		defer context.AfterFunc(limited, attached.Close)() // nothing else looks at a context from here on",
		New:  "",
		Test: givenUp + "nobody_reads",
	},
	{
		Name: "an input that nobody took is told as the end of a context",
		File: adapterStreams,
		Old:  `return fmt.Errorf("nobody took it in %s", inputTime)`,
		New:  "return limited.Err()",
		Test: givenUp + "nobody_answers",
	},
	{
		Name: "the input of a container stays open after its line",
		File: adapterStreams,
		Old:  "		defer attached.Close()\n",
		New:  "",
		Test: "TestOneLineIsWrittenToAContainer",
	},
	{
		Name: "a line for a container that takes none is lost in silence",
		File: adapterStreams,
		Old:  "one.Config == nil || !one.Config.OpenStdin",
		New:  "one.Config == nil",
		Test: "TestALineNeedsWhoTakesIt",
	},
	{
		Name: "a container that has not started has ended its output",
		File: adapterStreams,
		Old:  "err == nil && found.State.Started.IsZero()",
		New:  "err == nil && found.Owner.Part == engine.PartCache",
		Test: endsAsItself + "Output,_and_it_has_not_started_yet",
	},
	{
		Name: "the errors of a container are heard as what it says",
		File: adapterStreams,
		Old:  "stdcopy.StdCopy(w, io.Discard, log)",
		New:  "stdcopy.StdCopy(w, w, log)",
		Test: "TestAFloodIsReadWithItsLimit",
	},
	{
		Name: "a log that Docker cannot read has ended well",
		File: adapterStreams,
		Old:  "		w.CloseWithError(err)",
		New:  "		w.CloseWithError(map[bool]error{true: err}[false])",
		Test: "TestWhatDockerCannotReadIsAnError/Output",
	},
	{
		Name: "an output is heard again from its start",
		File: adapterStreams,
		Old:  "		asked.Since = since.Format(time.RFC3339Nano)",
		New:  "",
		Test: "TestALogIsAskedForAsItIsWritten",
	},
	{
		Name: "a program runs in a capsule",
		File: adapterStreams,
		Old:  "	case found.Owner.Part != engine.PartGateway:",
		New:  "	case found.Owner.Part == engine.PartCache:",
		Test: gatewayAlone,
	},
	{
		Name: "a program runs with no limit to what it says",
		File: adapterStreams,
		Old:  "limit <= 0",
		New:  "limit < 0",
		Test: gatewayAlone,
	},
	{
		Name: "what is dropped of a program is not told",
		File: adapterStreams,
		Old:  "h.dropped += int64(len(some) - fits)",
		New:  "h.dropped += 0",
		Test: "TestAProgramOfAGatewayIsAnswered",
	},
	{
		Name: "the input of a program never ends",
		File: adapterStreams,
		Old:  "			attached.CloseWrite()",
		New:  "			_ = attached",
		Test: "TestAProgramOfAGatewayIsAnswered",
	},
	{
		Name: "a program that reads nothing is never heard",
		File: adapterStreams,
		Old:  "	go func() { // a program may",
		New:  "	func() { // a program may",
		Test: "TestAProgramThatReadsNothingIsAnswered",
	},
	{
		Name: "a program goes on being heard after its context",
		File: adapterStreams,
		Old:  "	defer context.AfterFunc(ctx, attached.Close)()",
		New:  "",
		Test: "TestAProgramIsLeftWhenItsContextEnds",
	},
	{
		Name: "a program that Docker forgot is told as a gateway that is not there",
		File: adapterStreams,
		Old:  "return ended.ExitCode, ofProgram(err)",
		New:  "return ended.ExitCode, err",
		Test: "TestAProgramThatDockerForgotIsNoGatewayThatIsNotThere",
	},
	{
		Name: "a program that runs yet has ended well",
		File: adapterStreams,
		Old:  "err == nil && ended.Running",
		New:  "err == nil && ended.Running && ended.ExitCode > 0",
		Test: "TestAProgramThatMayRunYetHasNoCode",
	},
}
