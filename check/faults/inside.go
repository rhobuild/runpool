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
		Old:  "	for _, pid := range pids {\n",
		New: `	if err := write(filepath.Join(root, "cgroup.subtree_control"), "+memory"); err != nil {
		return err
	}
	for _, pid := range pids {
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
		Name: "a capsule that is shown the cgroups of the machine moves out of its limits",
		File: cgroup,
		Old:  `	if slices.Contains(pids, "0") {`,
		New:  `	if slices.Contains(pids, "-") {`,
		Test: delegated + "/it_is_the_cgroup_of_the_machine",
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
		Name: "a server of names that was not written is taken for one",
		File: resolver,
		Old: `		_ = file.Close() // The first failure says more.
		return fmt.Errorf("the server of names: %w", err)
`,
		New:    "		_ = err\n",
		Test:   "TestAServerOfNamesThatWasNotWrittenIsAnError",
		System: "linux",
	},
	{
		Name:   "a default route that is there already is passed over",
		File:   route,
		Old:    "|syscall.NLM_F_EXCL",
		Test:   "TestTheRouteIsAskedForWhole",
		System: "linux",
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
		Old:  `		if group == "" && named`,
		New:  "		if named",
		Test: asDocker,
	},
	{
		Name: "a number that an image gives for its user is looked for as a name",
		File: image,
		Old:  `	if text != "" && errors.Is(err, strconv.ErrSyntax) {`,
		New:  `	if text != "" {`,
		Test: asDocker,
	},
	{
		Name: "a number that has no name in the image is no user",
		File: image,
		Old:  `	return identity{home: "/", user: wanted}, nil`,
		New:  `	return identity{}, fmt.Errorf("the image names no user %d", wanted)`,
		Test: asDocker + "/4242",
	},
	{
		Name: "a user is a number that tells the system to change nothing",
		File: image,
		Old:  "strconv.ParseInt(text, 10, 32)",
		New:  "strconv.ParseInt(text, 10, 64)",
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
		Old:  `	return bin + ":" + imagePath(variables)`,
		New:  `	return imagePath(variables) + ":" + bin`,
		Test: "TestDockerFindsTheProgramsOfRunpoolFirst",
	},
	{
		Name: "an image with no path of its own is told that it lacks all",
		File: image,
		Old:  `	return "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"`,
		New:  `	return ""`,
		Test: "TestAnImageWithNoPathHasDockersOwn",
	},
	{
		Name: "an image is told that it lacks the iptables that Runpool brings",
		File: image,
		Old:  "	path := dockerPath(bin, o.Variables)\n",
		New:  "	path := imagePath(o.Variables)\n",
		Test: "TestAllThatAnImageLacksIsNamedAtOnce",
	},
	{
		Name: "docker is looked for where a job does not look",
		File: image,
		Old:  `find("docker", imagePath(o.Variables))`,
		New:  `find("docker", path)`,
		Test: "TestAllThatAnImageLacksIsNamedAtOnce",
	},
	{
		Name: "an image with no runner is taken for whole",
		File: image,
		Old:  "[]string{o.Runner[0], o.Listener}",
		New:  "[]string{o.Listener}",
		Test: "TestAllThatAnImageLacksIsNamedAtOnce",
	},
	{
		Name: "a file that nobody may run is taken for a program",
		File: image,
		Old:  " && info.Mode().Perm()&0o111 != 0",
		Test: "TestAProgramIsFoundAsAShellFindsIt",
	},
	{
		Name: "a program is looked for where the helper stands",
		File: image,
		Old:  "filepath.IsAbs(whole) && ",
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
