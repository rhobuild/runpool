// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package witness

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"syscall"
)

// countLost has the kernel say, beside a datagram, how many it had no room for until that one.
func countLost(_, _ string, socket syscall.RawConn) error {
	var refused error
	err := socket.Control(func(number uintptr) {
		refused = os.NewSyscallError("setsockopt", syscall.SetsockoptInt(int(number), syscall.SOL_SOCKET, syscall.SO_RXQ_OVFL, 1))
	})
	return errors.Join(err, refused)
}

// lost is an error when there were some. The kernel says nothing of none.
func lost(beside []byte) error {
	all, err := syscall.ParseSocketControlMessage(beside)
	if err != nil {
		return fmt.Errorf("what the kernel says beside a datagram: %w", err)
	}
	for _, one := range all {
		if one.Header.Level == syscall.SOL_SOCKET && one.Header.Type == syscall.SO_RXQ_OVFL && len(one.Data) >= 4 {
			return fmt.Errorf("the kernel had no room for %d datagrams", binary.NativeEndian.Uint32(one.Data))
		}
	}
	return nil
}
