// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	secretFile = "internal/credential/file.go"
	unreadable = "internal/credential/unreadable.go"
	toldToType = "TestAnUnreadableFileSaysWhatToType/"
	noSecret   = "TestWhatIsNoSecretIsRefused/"
)

func init() { List = append(List, opening...) }

// opening is what would leave an operator with a secret that the controller does
// not open, or let the controller take one that others may use.
var opening = []Fault{
	{
		Name: "a file that the controller cannot open is told as the system tells it",
		File: secretFile,
		Old:  "return nil, nil, r.whyClosed(path)",
		New:  "return nil, nil, err",
		Test: toldToType + "a_file_of_another_user",
	},
	{
		Name: "a file that everybody may read is taken for a closed one",
		File: secretFile,
		Old:  "info.Mode().Perm()&0o077 != 0",
		New:  "info.Mode().Perm()&0o070 != 0",
		Test: "TestOthersMayNotRead",
	},
	{
		Name: "an operator cannot accept a file that others may read",
		File: secretFile,
		Old:  " && !othersMayRead",
		Test: "TestOthersMayNotRead",
	},
	{
		Name: "an empty file is taken for a secret",
		File: secretFile,
		Old:  "text.IsZero()",
		New:  "false",
		Test: noSecret + "an_empty_file",
	},
	{
		Name: "a file of any size is held in memory",
		File: secretFile,
		Old:  "len(data) > maxSecretFileBytes",
		New:  "false",
		Test: noSecret + "a_file_over_the_limit",
	},
	{
		Name: "a pipe is read as if it were a file",
		File: secretFile,
		Old:  "!info.Mode().IsRegular()",
		New:  "info.IsDir()",
		Test: noSecret + "a_pipe_where_nobody_writes",
	},
	{
		Name: "a folder that is in the place of the file gets the mode of a file",
		File: secretFile,
		Old: `			if err := regular(path, info); err != nil {
				return err
			}
`,
		Test: noSecret + "a_closed_folder",
	},
	{
		Name: "a link is judged by a mode of its own",
		File: secretFile,
		Old:  "stat: os.Stat,",
		New:  "stat: os.Lstat,",
		Test: "TestTheSystemClosesAFile/a_closed_file",
	},
	{
		Name: "the controller waits for ever for who writes to a pipe",
		File: secretFile,
		Old:  "os.O_RDONLY|syscall.O_NONBLOCK",
		New:  "os.O_RDONLY",
		Test: noSecret + "a_pipe_where_nobody_writes",
	},
	{
		Name: "a closed folder is taken for a closed file",
		File: secretFile,
		Old:  "at != path && !r.may(0o1, info)",
		New:  "false",
		Test: toldToType + "a_closed_folder",
	},
	{
		Name: "the bits of the others are taken for those of a group of the controller",
		File: secretFile,
		Old:  "slices.Contains(r.groups, int(group))",
		New:  "group == math.MaxUint32",
		Test: toldToType + "a_file_that_is_closed_to_the_group_of_the_reader",
	},
	{
		Name: "an operator types a command that cannot correct it",
		File: unreadable,
		Old:  "	if u.Why == AnotherRule {\n		return nil\n	}\n",
		Test: toldToType + "modes_that_let_it_in",
	},
	{
		Name: "a folder below the closed one stays closed",
		File: unreadable,
		Old:  `strings.Count(strings.TrimPrefix(u.Path, u.Folder), "/")`,
		New:  "1",
		Test: toldToType + "a_closed_folder_with_others_below",
	},
	{
		Name: "a folder opens to every account of the host",
		File: unreadable,
		Old:  "sudo chmod ug+x ",
		New:  "sudo chmod a+x ",
		Test: toldToType + "a_closed_folder",
	},
	{
		Name: "an operator closes to the controller a file that he owns",
		File: "internal/credential/credential.go",
		Old:  "if !owned {",
		New:  "if false {",
		Test: "TestARefusalOfAModeSaysWhoOwnsIt",
	},
	{
		Name: "the commands give the file to root when the controller is another user",
		File: unreadable,
		Old:  "u.Reader != 0",
		New:  "false",
		Test: toldToType + "a_reader_that_is_not_root",
	},
	{
		Name: "the commands name a folder that the host does not have",
		File: unreadable,
		Old:  "folder := onHost",
		New:  "folder := u.Path",
		Test: "TestTheCommandsHaveThePathOfTheHost",
	},
	{
		Name: "a path with a space is two words of the command",
		File: unreadable,
		Old:  "bare.MatchString(path)",
		New:  "bare != nil",
		Test: toldToType + "a_path_with_a_space_and_a_quote",
	},
	{
		Name: "a quote in a path ends the word of the command",
		File: unreadable,
		Old:  "strings.ReplaceAll(path, \"'\", `'\\''`)",
		New:  "path",
		Test: toldToType + "a_path_with_a_space_and_a_quote",
	},
}
