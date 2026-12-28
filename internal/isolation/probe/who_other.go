// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build !linux

package probe

import (
	"errors"
	"net"
	"syscall"
)

// keepWho and who are of Linux, where every container is.
func keepWho(string, string, syscall.RawConn) error { return errors.ErrUnsupported }

func who(net.Conn) (answer, error) { return answer{}, errors.ErrUnsupported }
