// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package credential

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Reason is why a file of a secret is not read.
type Reason string

const (
	// ClosedFolder is a folder on the way that does not let the reader pass.
	ClosedFolder Reason = "a closed folder"
	// ClosedFile is a file whose mode does not let the reader open it.
	ClosedFile Reason = "a closed file"
	// OpenToOthers is one that others than its owner may use.
	OpenToOthers Reason = "a file open to others"
	// AnotherRule is all that is no mode: an access list, a link that leaves the
	// folder, or a security module of the host.
	AnotherRule Reason = "another rule"
)

// Unreadable is a file of a secret that the controller may not open, or that it
// refuses for its mode.
type Unreadable struct {
	// Path is the file as the controller knows it. In a container it is the path
	// inside, and the host may have the same file at another.
	Path string
	Why  Reason
	// Folder is the first one that is closed, when that is why.
	Folder string
	// Mode and Owner are those of that folder, or else of the file. With
	// AnotherRule there is none.
	Mode  fs.FileMode
	Owner uint32
	// Reader and Group are those that the controller runs as.
	Reader, Group uint32
}

func (u *Unreadable) Error() string {
	who := fmt.Sprintf("user %d", u.Reader)
	if u.Reader == 0 {
		who = "root, with no capability to pass over a mode,"
	}
	has := fmt.Sprintf("belongs to user %d and has the mode %#o", u.Owner, u.Mode)
	var what string
	switch u.Why {
	case ClosedFolder:
		what = fmt.Sprintf("%s cannot reach the secret file %s: the folder %s %s", who, u.Path, u.Folder, has)
	case ClosedFile:
		what = fmt.Sprintf("%s cannot open the secret file %s: it %s", who, u.Path, has)
	case OpenToOthers:
		what = fmt.Sprintf("others may use the secret file %s: it %s", u.Path, has)
	case AnotherRule:
		return fmt.Sprintf("the system does not let user %d open the secret file %s, and no mode on the way says why: "+
			"look for an access list, a link that leaves its folder, or a security module such as SELinux", u.Reader, u.Path)
	}
	return what + "; type this on the host, where the path may be another: " + strings.Join(u.Commands(u.Path), " && ")
}

// Commands are what an operator types on the host to correct it, all of them and
// in their order. They take the path that the file has there, which whoever knows
// the mounts of the container can say. There is none when no mode is the cause.
//
// The file gets its owner and its mode, whichever was wrong: the mode alone would
// close it to a reader that opened it as one of the others. It gets them before a
// folder opens, since a closed folder may be all that kept a file from others.
//
// A folder keeps its owner and lets the group of the reader pass, in the place of
// the group that it had. No other account gets to what else it holds.
func (u *Unreadable) Commands(onHost string) []string {
	if u.Why == AnotherRule {
		return nil
	}
	owner, group := "root:root", "root"
	if u.Reader != 0 {
		owner = fmt.Sprint(u.Reader)
	}
	if u.Group != 0 {
		group = fmt.Sprint(u.Group)
	}
	typed := []string{"sudo chown " + owner + " " + quoted(onHost), "sudo chmod 600 " + quoted(onHost)}
	if u.Why != ClosedFolder {
		return typed
	}
	// Nobody has seen those that are below the closed one.
	var folders []string
	folder := onHost
	for range strings.Count(strings.TrimPrefix(u.Path, u.Folder), "/") {
		folder = filepath.Dir(folder)
		folders = append(folders, quoted(folder))
	}
	slices.Reverse(folders)
	way := strings.Join(folders, " ")
	return append(typed, "sudo chgrp "+group+" "+way, "sudo chmod ug+x "+way)
}

// bare is a path that a shell takes as it is.
var bare = regexp.MustCompile(`^[\w/.,:=@%+-]+$`)

// quoted is a path as one word of a shell.
func quoted(path string) string {
	if bare.MatchString(path) {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}
