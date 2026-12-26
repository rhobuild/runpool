// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	fakeContainers = "internal/engine/enginetest/containers.go"
	fakeFiles      = "internal/engine/enginetest/files.go"
	fakeStream     = "internal/engine/enginetest/stream.go"
	fakeRun        = "internal/engine/enginetest/run.go"
	fakeObjects    = "internal/engine/enginetest/objects.go"
	fakeNetworks   = "internal/engine/enginetest/networks.go"
	fakeImages     = "internal/engine/enginetest/images.go"
	realSuite      = "internal/engine/enginetest/suite_real.go"
	fakeFaults     = "internal/engine/enginetest/faults.go"
	fakeOutage     = "internal/engine/enginetest/outage.go"

	suite = "TestTheFakeKeepsThePort/"
)

func init() { List = append(List, fake...) }

// fake is what would make the engine of the tests kinder than a real one, or
// other than it. A mistake of the program would then pass every test that uses
// it, and be seen first on somebody's machine.
var fake = []Fault{
	{
		Name: "a test sees no container that is made with no limit",
		File: fakeContainers,
		Old:  "	if err := c.Check(); err != nil {",
		New:  "	if err := c.Check(); false {",
		Test: suite + "refuses_a_container_that_Check_refuses",
	},
	{
		Name: "a test sees no volume that an engine makes for nobody",
		File: fakeContainers,
		Old:  `		if name != "" && e.find(engine.KindVolume, name) == nil {`,
		New:  "		if false {",
		Test: suite + "says_what_is_not_there",
	},
	{
		Name: "a test sees no container on the network of another",
		File: fakeContainers,
		Old:  "		case on.Owner != c.NetworkOwner():",
		New:  "		case on.Owner.Part != engine.PartNetwork:",
		Test: suite + "puts_a_container_on_the_network_of_its_own",
	},
	{
		Name: "a test sees no gateway on the uplink of another instance",
		File: fakeNetworks,
		Old:  "out.Owner != (engine.Owner{Instance: gateway.Owner.Instance, Part: engine.PartUplink})",
		New:  "false",
		Test: suite + "opens_the_network_of_a_job",
	},
	{
		Name: "a test sees no file that comes too late",
		File: fakeFiles,
		Old:  "	case !c.state.Started.IsZero():",
		New:  "	case false:",
		Test: suite + "copies_nothing_after_the_start",
	},
	{
		Name: "a link that a test copies leads nowhere",
		File: fakeFiles,
		Old:  "			text = []byte(head.Linkname) // where a MapFS has it",
		New:  "",
		Test: suite + "copies_nothing_after_the_start",
	},
	{
		Name: "a test takes the errors of a program for its answers",
		File: fakeContainers,
		Old:  "c.out, aside{c.out}))",
		New:  "c.out, c.out))",
		Test: suite + "tells_how_a_container_ended",
	},
	{
		Name: "a test hears again what was heard before",
		File: fakeContainers,
		Old:  "c.out.from(ctx, since)",
		New:  "c.out.from(ctx, time.Time{})",
		Test: suite + "hears_the_standard_output_from_a_moment_on",
	},
	{
		Name: "a test hears what no engine kept",
		File: fakeStream,
		Old:  "s.most > 0 && s.last.size >= s.most",
		New:  "false",
		Test: suite + "keeps_no_more_of_an_output_than_its_limit",
	},
	{
		Name: "a test never sees the end of who listens to a busy job",
		File: fakeStream,
		Old:  "r.until < 0 && r.ctx.Err() != nil",
		New:  "false",
		Test: "TestTheFakeEndsAReadOfOneThatGoesOn",
	},
	{
		Name: "a test takes a container that never started for one that ended",
		File: fakeContainers,
		Old:  `			return 0, fmt.Errorf("read what the container %q writes, which has not started", c.spec.Name)`,
		New:  "			return 0, nil",
		Test: suite + "tells_how_a_container_ended",
	},
	{
		Name: "a program of the tests waits for more than its one line",
		File: fakeContainers,
		Old:  "		c.in.end()\n		return none{}, nil",
		New:  "		return none{}, nil",
		Test: suite + "gives_one_line_and_no_more",
	},
	{
		Name: "a test sees no job that is run twice",
		File: fakeContainers,
		Old:  `		return fmt.Errorf("start the container %q, which ended already", c.spec.Name)`,
		New:  "		return nil",
		Test: suite + "starts_a_container_once",
	},
	{
		Name: "the cgroups of the machine are taken for those of a container",
		File: realSuite,
		Old:  `!strings.HasSuffix(line, ":/")`,
		New:  `line == ""`,
		Test: "TestWhoseCgroupsAContainerSees",
	},
	{
		Name: "a health check that runs beside a job is not seen",
		File: realSuite,
		Old:  "slices.Equal(words, []string{GuestPath, GuestCheck})",
		New:  "false",
		Test: "TestTheGuestSeesAHealthCheck/that_runs",
	},
	{
		Name: "a guest that sees no process says that no health check runs",
		File: realSuite,
		Old:  "	if !itself {",
		New:  "	if false {",
		Test: "TestTheGuestSeesAHealthCheck/where_it_sees_no_process",
	},
	{
		Name: "a container of the tests never obeys, whatever its program does",
		File: fakeRun,
		Old:  "	close(c.stop)\n",
		New:  "",
		Test: suite + "ends_one_that_does_not_end_by_itself",
	},
	{
		Name: "a test sees no program that runs beside a job",
		File: fakeRun,
		Old:  "		case c.spec.Owner.Part != engine.PartGateway:",
		New:  "		case false:",
		Test: suite + "runs_a_program_in_a_gateway_alone",
	},
	{
		Name: "a test is not told how much of an answer was dropped",
		File: fakeRun,
		Old:  "int64(len(a.output) - len(kept))",
		New:  "0",
		Test: suite + "runs_a_program_in_a_gateway_alone",
	},
	{
		Name: "a program of the tests ends well when its gateway goes",
		File: fakeRun,
		Old:  "				code = killed // with its gateway, whatever it says",
		New:  "",
		Test: "TestTheFakeCutsAProgramOfAGateway",
	},
	{
		Name: "a test sees no removal of what is somebody else's",
		File: fakeObjects,
		Old:  "		if found.Owner != o.Owner {",
		New:  "		if false {",
		Test: suite + "leaves_what_has_another_owner",
	},
	{
		Name: "a test sees no removal of what version 1 made",
		File: fakeObjects,
		Old:  `		if o.Owner.Part == "" {`,
		New:  "		if false {",
		Test: suite + "lists_what_each_instance_has",
	},
	{
		Name: "a test is not shown the work that a container leaves",
		File: fakeObjects,
		Old:  " || o.with == gone.ID",
		New:  "",
		Test: suite + "removes_the_work_of_a_container_with_it",
	},
	{
		Name: "a test sees no network that goes before its gateway",
		File: fakeObjects,
		Old:  "c.state.Running && slices.Contains(c.on, of.ID)",
		New:  "false",
		Test: suite + "opens_the_network_of_a_job",
	},
	{
		Name: "a test sees no list that was asked for nobody",
		File: fakeObjects,
		Old:  `		if instance == "" {`,
		New:  "		if false {",
		Test: suite + "lists_what_each_instance_has",
	},
	{
		Name: "each start of the tests makes one more uplink",
		File: fakeNetworks,
		Old:  "o.Kind == engine.KindNetwork && o.Owner == owner",
		New:  "false",
		Test: suite + "makes_one_uplink_for_an_instance",
	},
	{
		Name: "a test takes the network of somebody else for a name that is taken",
		File: fakeNetworks,
		Old:  `fmt.Errorf("make the uplink of %s: %w", instance, engine.ErrForeignResource)`,
		New:  "err",
		Test: "TestTheFakeGivesNobodysNetworkForAnUplink",
	},
	{
		Name: "a test makes the uplink of every instance",
		File: fakeNetworks,
		Old:  "!engine.OneInstance(instance)",
		New:  `instance == ""`,
		Test: suite + "makes_one_uplink_for_an_instance",
	},
	{
		Name: "a test makes a volume that has no name",
		File: fakeObjects,
		Old:  `name == "" || `,
		New:  "",
		Test: suite + "keeps_a_volume_that_has_a_name",
	},
	{
		Name: "a test marks a volume as of every instance",
		File: fakeObjects,
		Old:  "!engine.OneInstance(o.Instance)",
		New:  `o.Instance == ""`,
		Test: suite + "keeps_a_volume_that_has_a_name",
	},
	{
		Name: "a test is not told of the networks of others",
		File: fakeNetworks,
		Old:  "		if o.Kind == engine.KindNetwork {\n			all",
		New:  "		if o.Kind == engine.KindNetwork && o.Owner.Part != \"\" {\n			all",
		Test: suite + "tells_the_range_of_every_network",
	},
	{
		Name: "a test waits for ever for the news of a network",
		File: fakeNetworks,
		Old:  "	e.changes++\n",
		New:  "",
		Test: suite + "tells_of_a_new_network",
	},
	{
		Name: "a test sees no password that goes to another registry",
		File: fakeImages,
		Old:  "login != nil && login.Registry != registry",
		New:  "false",
		Test: suite + "pulls_the_image_that_was_named_and_no_other",
	},
	{
		Name: "a test sees no image of whatever its tag has that day",
		File: fakeImages,
		Old:  "_, ok := named.(reference.Digested); !ok {",
		New:  "_, ok := named.(reference.Digested); !ok && false {",
		Test: suite + "pulls_the_image_that_was_named_and_no_other",
	},
	{
		Name: "a tag of the tests never moves",
		File: fakeImages,
		Old:  "slices.Backward(e.served)",
		New:  "slices.All(e.served)",
		Test: "TestTheFakeHasRegistries",
	},
	{
		Name: "a test never sees what a lost answer made",
		File: fakeFaults,
		Old:  "		lost, err := do(ctx)",
		New:  "		lost, err := answer, error(nil)",
		Test: "TestTheFakeLosesAnAnswer/and_what_it_made_is_found",
	},
	{
		Name: "a test takes an output that was lost for a whole one",
		File: fakeFaults,
		Old:  "			end(fault.err) // so it gives what there is, and waits for no more",
		New:  "			fault.err = nil",
		Test: "TestTheFakeLosesAnAnswer/of_a_call_that_would_go_on",
	},
	{
		Name: "a test that breaks each call in its turn breaks the first one alone",
		File: fakeFaults,
		Old:  "b.came <= b.skip",
		New:  "false",
		Test: "TestTheFakeFails/after_some_that_pass",
	},
	{
		Name: "a test never sees a job that ended with its engine",
		File: fakeOutage,
		Old:  "		if killed && !e.facts.Outlives {",
		New:  "		if false {",
		Test: "TestTheFakeGoesAwayAndComesBack/killed",
	},
	{
		Name: "a test loses the jobs that outlive their engine",
		File: fakeOutage,
		Old:  "	if !killed && !e.facts.Outlives {",
		New:  "	if !killed {",
		Test: "TestTheFakeGoesAwayAndComesBack/by_an_order,_and_its_containers_outlive_it",
	},
}
