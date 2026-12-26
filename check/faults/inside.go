// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	cgroup    = "internal/helper/cgroup.go"
	image     = "internal/helper/image.go"
	resolver  = "internal/helper/network.go"
	route     = "internal/helper/route_linux.go"
	delegated = "TestTheProcessesLeaveBeforeTheLimitsAreGiven"
	servers   = "TestTheGatewayIsTheOnlyServerOfNames"
	asDocker  = "TestTheUserIsReadAsDockerReadsIt"
)

func init() { List = append(List, inside...) }

// inside is what would give a job another machine than the one that its image
// and its order say.
var inside = []Fault{
	{
		Name: "the limits are given while the capsule's own group has processes",
		File: cgroup,
		Old:  "	for _, pid := range strings.Fields(string(held)) {\n",
		New: `	if err := write(filepath.Join(root, "cgroup.subtree_control"), "+memory"); err != nil {
		return err
	}
	for _, pid := range strings.Fields(string(held)) {
`,
		Test: delegated + "/all_is_there",
	},
	{
		Name: "a capsule with no controller starts, and no limit works in it",
		File: cgroup,
		Old:  "	if len(names) == 0 {",
		New:  "	if false {",
		Test: delegated + "/there_is_no_controller",
	},
	{
		Name: "a capsule starts though the kernel gave its Docker no limit",
		File: cgroup,
		Old:  `		return fmt.Errorf("give the controllers %v: %w", names, err)`,
		New:  "		return nil",
		Test: "TestAGroupThatTheKernelRefusesIsAnError",
	},
	{
		Name: "a job asks the servers of names that Docker wrote",
		File: resolver,
		Old:  "os.O_WRONLY|os.O_TRUNC",
		New:  "os.O_WRONLY|os.O_APPEND",
		Test: servers,
	},
	{
		Name: "the file of the server of names is replaced, and Docker mounted the old one",
		File: resolver,
		Old:  "	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)\n",
		New: `	file, err := os.Create(path + ".new")
	if err == nil {
		err = os.Rename(path+".new", path)
	}
`,
		Test: servers,
	},
	{
		Name:   "the default route has no gateway",
		File:   route,
		Old:    "syscall.RTA_GATEWAY",
		New:    "syscall.RTA_DST",
		Test:   "TestTheRouteIsAskedForWhole",
		System: "linux",
	},
	{
		Name:   "the kernel says no to the route, and that is taken for a yes",
		File:   route,
		Old:    "			return syscall.Errno(-number)",
		New:    "			return nil",
		Test:   "TestTheKernelsAnswerIsRead",
		System: "linux",
	},
	{
		Name:   "a capsule starts with no way to its gateway",
		File:   route,
		Old:    "	if err := acknowledged(answer[:size]); err != nil {",
		New:    "	if size == 0 {",
		Test:   "TestARefusedRouteIsAnError",
		System: "linux",
	},
	{
		Name: "the group that an image gives beside its user is passed over",
		File: image,
		Old:  `	if group != "" {`,
		New:  `	if group == "-" {`,
		Test: asDocker,
	},
	{
		Name: "a user that has a group beside it keeps the others",
		File: image,
		Old:  "		groups = []string{first}\n",
		Test: asDocker,
	},
	{
		Name: "a number that an image gives for its user is looked for as a name",
		File: image,
		Old:  "	if _, err := number(name); err != nil {",
		New:  "	if _, err := number(name); true {",
		Test: asDocker,
	},
	{
		Name: "a number that has no name in the image is no user",
		File: image,
		Old:  "		if !errors.As(err, &unknown) {",
		New:  "		if errors.As(err, &unknown) {",
		Test: asDocker + "/2000000001",
	},
	{
		Name: "a user is a number that tells the system to change nothing",
		File: image,
		Old:  "strconv.ParseUint(text, 10, 31)",
		New:  "strconv.ParseUint(text, 10, 32)",
		Test: "TestAUserIsANumberThatAnIntHolds",
	},
	{
		Name: "the first value of a variable counts, and not the last",
		File: image,
		Old:  "			value = text\n",
		New:  "			return text\n",
		Test: "TestTheLastValueOfAVariableCounts",
	},
	{
		Name: "a variable of the image speaks to the helper",
		File: image,
		Old:  `variable(variables, "PATH")`,
		New:  `os.Getenv("PATH")`,
		Test: "TestAVariableOfTheImageChangesNothing",
	},
	{
		Name: "the Docker of a job finds the iptables of the image before Runpool's",
		File: image,
		Old:  `	return order.BinFolder + ":" + variable(variables, "PATH")`,
		New:  `	return variable(variables, "PATH") + ":" + order.BinFolder`,
		Test: "TestDockerFindsTheProgramsOfRunpoolFirst",
	},
	{
		Name: "a file that nobody may run is taken for a program",
		File: image,
		Old:  " && info.Mode().Perm()&0o111 != 0",
		Test: "TestAProgramIsFoundAsAShellFindsIt",
	},
	{
		Name: "an image is told of one program that it lacks, and then of the next",
		File: image,
		Old: `		if _, ok := find(program, path); !ok {
			names = append(names, "the program "+program)
`,
		New: `		if _, ok := find(program, path); !ok {
			return append(names, "the program "+program)
`,
		Test: "TestAllThatAnImageLacksIsNamedAtOnce",
	},
	{
		Name: "an image with no docker for the steps of a job is taken for whole",
		File: image,
		Old:  `		names = append(names, "the program docker")` + "\n",
		Test: "TestAllThatAnImageLacksIsNamedAtOnce",
	},
}
