// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package regularfile opens what a person put on the machine for Runpool to read,
// and says what closes it: its configuration, a secret, a file for the jobs. Such a
// path may lead to a folder, a pipe or a device, and to another file from one moment
// to the next.
package regularfile

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"syscall"
)

// Disk is where a name is looked for: Machine, or an *os.Root, whose names stay below it.
type Disk interface {
	OpenFile(name string, flag int, mode fs.FileMode) (*os.File, error)
	Stat(name string) (fs.FileInfo, error)
}

// Machine is the disk on which a name is any path.
type Machine struct{}

// OpenFile is that of the package os.
func (Machine) OpenFile(name string, flag int, mode fs.FileMode) (*os.File, error) {
	return os.OpenFile(name, flag, mode)
}

// Stat is that of the package os.
func (Machine) Stat(name string) (fs.FileInfo, error) { return os.Stat(name) }

// NotRegular is the error for what is there and is no regular file.
type NotRegular struct{ Mode fs.FileMode }

func (n *NotRegular) Error() string { return "it is not a regular file" }

// ErrChanged is the error for a file that somebody writes while it is read.
var ErrChanged = errors.New("it changed while it was read")

// Open opens a regular file to read it, and says what it is by the descriptor that
// will be read. What is no regular file is a *NotRegular, also when nobody may open
// it, and nobody waits for it: without O_NONBLOCK a pipe holds whoever opens it until
// somebody writes there. The flag changes nothing for a regular file.
func Open(on Disk, name string) (*os.File, fs.FileInfo, error) {
	file, err := on.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		if info, unknown := on.Stat(name); unknown == nil && !info.Mode().IsRegular() {
			err = &NotRegular{Mode: info.Mode()}
		}
		return nil, nil, err
	}
	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = &NotRegular{Mode: info.Mode()}
	}
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	return file, info, nil
}

// AtMost gives what a file has. Of one that has more than limit it gives one byte
// more than that and no further, so whoever asks finds it too long and holds little.
func AtMost(limit int, file io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(file, int64(limit)+1))
}

// Read opens a regular file and gives what it has, as AtMost does, and what it was
// when it was opened. One that somebody writes at the same time is ErrChanged: half
// of a file may well pass for a whole one.
func Read(limit int, on Disk, name string) ([]byte, fs.FileInfo, error) {
	file, info, err := Open(on, name)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	data, err := still(limit, file, info)
	return data, info, err
}

// still reads a file that has to be as it was, by its size and the time of its last
// change.
func still(limit int, file *os.File, was fs.FileInfo) ([]byte, error) {
	data, err := AtMost(limit, file)
	if err != nil {
		return nil, err
	}
	is, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if is.Size() != was.Size() || !is.ModTime().Equal(was.ModTime()) {
		return nil, ErrChanged
	}
	return data, nil
}
