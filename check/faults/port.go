// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	portContainer = "internal/engine/container.go"
	portImage     = "internal/engine/image.go"
	portOutput    = "internal/engine/output.go"
	portOwned     = "internal/engine/owned.go"
)

func init() { List = append(List, port...) }

// port is what would let a container be made with less than Runpool promises of
// it, or be read, printed or removed as it must not.
var port = []Fault{
	{
		Name: "a container is made with no limit of processes",
		File: portContainer,
		Old:  "	case l.Processes <= 0:",
		New:  "	case false:",
		Test: "TestAContainerHasEachLimit/processes",
	},
	{
		Name: "a container is made of whatever its tag has that day",
		File: portContainer,
		Old:  "	case !Pinned(c.Image):",
		New:  `	case c.Image == "":`,
		Test: "TestAnImageIsNamedByItsBytes",
	},
	{
		Name: "a capsule is made that a restart takes for nobody's",
		File: portContainer,
		Old:  `		if c.Owner.Runner == "" {`,
		New:  "		if false {",
		Test: "TestAContainerIsFoundAgain/a_capsule_of_no_runner",
	},
	{
		Name: "a gateway has the rights of a job",
		File: portContainer,
		Old:  "	if (c.Rights == RightsGateway) != (c.Owner.Part == PartGateway) {",
		New:  "	if false {",
		Test: "TestAContainerMayDoWhatItsPartAsks/a_gateway_with_the_rights_of_a_job",
	},
	{
		Name: "a wall with a wrong name is taken for none",
		File: portContainer,
		Old:  `			return fmt.Errorf("the wall %q is not known", c.Wall)`,
		New:  "			return nil",
		Test: "TestAContainerMayDoWhatItsPartAsks/a_wall_that_is_not_known",
	},
	{
		Name: "a gateway may write in its root",
		File: portContainer,
		Old:  "	if c.Rights == RightsGateway && !c.ReadOnly {",
		New:  "	if false {",
		Test: "TestAContainerMayDoWhatItsPartAsks/a_gateway_that_may_write_in_its_root",
	},
	{
		Name: "a gateway changes a setting of the whole machine",
		File: portContainer,
		Old:  ` || !strings.HasPrefix(name, "net.")`,
		Test: "TestAContainerMayDoWhatItsPartAsks/a_setting_of_the_whole_machine",
	},
	{
		Name: "the password of a registry goes to a log",
		File: portImage,
		Old:  "slog.StringValue(l.Registry)",
		New:  "slog.StringValue(l.Registry + l.User + l.Password())",
		Test: "TestALoginIsNotPrinted",
	},
	{
		Name: "the password of a registry goes to an error",
		File: portImage,
		Old:  "fmt.Fprint(state, l.Registry)",
		New:  "fmt.Fprint(state, l.Registry, l.User, l.Password())",
		Test: "TestALoginIsNotPrinted",
	},
	{
		Name: "a container is read with no limit",
		File: portOutput,
		Old:  "	if b.Line <= 0 || b.Bytes <= 0 || b.Every < 0 {",
		New:  "	if false {",
		Test: "TestEachReadHasALimit",
	},
	{
		Name: "a container is heard for longer than its window takes",
		File: portOutput,
		Old:  "			if given+len(part) <= b.Bytes {",
		New:  "			if given <= b.Bytes {",
		Test: "TestWhatIsOverTheBoundIsDropped/more_than_a_window_takes",
	},
	{
		Name: "a capsule that once said too much is never heard again",
		File: portOutput,
		Old:  "began, given = time.Now(), 0",
		New:  "began = time.Now()",
		Test: "TestWhatIsOverTheBoundIsDropped/a_window_that_is_over",
	},
	{
		Name: "the end of a line that is too long is taken for a word",
		File: portOutput,
		Old:  "		if err == nil && !cut && len(part) <= b.Line {",
		New:  "		if err == nil && len(part) <= b.Line {",
		Test: "TestWhatIsOverTheBoundIsDropped/the_end_of_a_long_line_reads_as_another",
	},
	{
		Name: "an engine that went away is taken for a container that ended",
		File: portOutput,
		Old:  "		case errors.Is(err, io.EOF):",
		New:  "		case errors.Is(err, io.EOF), true:",
		Test: "TestAReadThatBreaksSaysSo",
	},
	{
		Name: "what version 2 makes has the label by which version 1 removes",
		File: portOwned,
		Old:  "	labels := map[string]string{}\n",
		New:  "	labels := map[string]string{labelManaged: \"true\"}\n",
		Test: "TestNeitherVersionTakesWhatTheOtherMade",
	},
	{
		Name: "a removal ends at the first thing that stays",
		File: portOwned,
		Old:  "			stay = append(stay, fmt.Errorf(\"remove the %s %s: %w\", one.Kind, one.Name, err))",
		New:  "			return fmt.Errorf(\"remove the %s %s: %w\", one.Kind, one.Name, err)",
		Test: "TestRemovalTellsWhatStays",
	},
	{
		Name: "a network is removed before the containers that hold it",
		File: portOwned,
		Old:  "[]ObjectKind{KindContainer, KindNetwork, KindVolume}",
		New:  "[]ObjectKind{KindNetwork, KindContainer, KindVolume}",
		Test: "TestRemovalTellsWhatStays",
	},
}
