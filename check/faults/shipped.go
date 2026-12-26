// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

func init() { List = append(List, shippedImages...) }

const (
	judgesImages = "check/images.go"
	itHolds      = "TestAnImageIsJudgedByWhatItHolds/"
)

// shippedImages is what would let an image be published that nobody meant.
var shippedImages = []Fault{
	{
		Name: "a shell in the image of the controller passes",
		File: judgesImages,
		Old:  `bytes.HasPrefix(all, []byte("\x7fELF"))`,
		New:  "false",
		Test: itHolds + "a_shell_is_in_the_one_of_the_controller",
	},
	{
		Name: "each file that begins otherwise than a program is told as one",
		File: judgesImages,
		Old:  `bytes.HasPrefix(all, []byte("\x7fELF"))`,
		New:  "len(all) > 0",
		Test: itHolds + "both_are_what_they_have_to_be",
	},
	{
		Name: "an image with another program than the compiled one passes",
		File: judgesImages,
		Old:  "!bytes.Equal(program, built)",
		New:  "len(built) == 0",
		Test: itHolds + "the_supervisor_is_another_one",
	},
	{
		Name: "an image that does not start passes",
		File: judgesImages,
		Old:  "err == nil && o.code != 0",
		New:  "err != nil",
		Test: itHolds + "the_controller_does_not_start",
	},
	{
		Name: "a container that Docker did not start is a fault of the image",
		File: judgesImages,
		Old:  "err == nil && o.code == 125",
		New:  "false",
		Test: itHolds + "Docker_starts_no_controller",
	},
	{
		Name: "what the rules of Docker refuse is not told",
		File: judgesImages,
		Old:  "range says.Warnings {",
		New:  "range says.Warnings[:0] {",
		Test: itHolds + "a_rule_refuses_a_line",
	},
	{
		Name: "a Dockerfile that Docker refused with no word passes",
		File: judgesImages,
		Old:  "err != nil || o.code != 0 && len(found) == 0",
		New:  "err != nil",
		Test: itHolds + "Docker_refuses_and_does_not_say_what",
	},
	{
		Name: "with no engine of Docker the images hold",
		File: judgesImages,
		Old:  `v.left = []string{"the images, since " + none}`,
		New:  `v.waits = []string{"the images, since " + none}`,
		Test: itHolds + "no_engine_answers",
	},
	{
		Name: "the image that is started is the one that took its name",
		File: judgesImages,
		Old:  `t.inside(ctx, id, "version", "--json")`,
		New:  `t.inside(ctx, "runpool-check:"+one.name+id[:0], "version", "--json")`,
		Test: itHolds + "both_are_what_they_have_to_be",
	},
	{
		Name: "an image is built for the platform that a person set",
		File: judgesImages,
		Old:  `t.run(ctx, anyPlatform, "docker", append(build, "--output",`,
		New:  `t.run(ctx, nil, "docker", append(build, "--output",`,
		Test: itHolds + "both_are_what_they_have_to_be",
	},
	{
		Name: "a container stays when its program ends",
		File: judgesImages,
		Old:  `"run", "--rm",`,
		New:  `"run",`,
		Test: itHolds + "both_are_what_they_have_to_be",
	},
	{
		Name: "a container goes on when its call is cut",
		File: judgesImages,
		Old:  `"docker", "rm", "--force", "--volumes", name`,
		New:  `"docker", "version"`,
		Test: "TestACutCallLeavesNoContainer/running",
	},
	{
		Name: "a container that had not begun stays when its call is cut",
		File: judgesImages,
		Old:  `"docker", "rm", "--force", "--volumes", name`,
		New:  `"docker", "kill", name`,
		Test: "TestACutCallLeavesNoContainer/created",
	},
	{
		Name: "the images hold the programs of an older build when the new one fails",
		File: "check/build.go",
		Old:  `err = fmt.Errorf("the build failed: %s", o.said())`,
		New:  "err = nil",
		Test: itHolds + "the_programs_are_not_built_and_no_place_is_named",
	},
	{
		Name: "a base that the registry refuses once is not asked for again",
		File: judgesImages,
		Old:  "return again.Do(ctx, func(string) {}, func(ctx context.Context) error {",
		New: "return func(_ func(string), one func(context.Context) error) error { _ = again.Do; return one(ctx) }(" +
			"func(string) {}, func(ctx context.Context) error {",
		Test: "TestABaseIsBroughtBeforeItsBuild",
	},
}
