// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

// Resources are a part of the machine: billionths of a processor, and bytes of memory
// and of swap. That of a runner is all that it takes, its gateway included.
type Resources struct{ NanoCPUs, MemoryBytes, SwapBytes int64 }

func (s Resources) less(t Resources) Resources {
	return Resources{s.NanoCPUs - t.NanoCPUs, s.MemoryBytes - t.MemoryBytes, s.SwapBytes - t.SwapBytes}
}

// Fit is how many runners of this size fit in what is free. What a size does
// not ask for does not limit it, though the machine has less than none left.
func (s Resources) Fit(free Resources) int {
	most := int64(-1)
	for _, part := range [...]struct{ takes, free int64 }{
		{s.NanoCPUs, free.NanoCPUs}, {s.MemoryBytes, free.MemoryBytes}, {s.SwapBytes, free.SwapBytes},
	} {
		if part.takes <= 0 {
			continue
		}
		if n := max(0, part.free/part.takes); most < 0 || n < most {
			most = n
		}
	}
	return int(max(0, most))
}

// Taken is what of the machine these runners have. Whatever is not removed holds its place, also a probe
// and one that has finished, since its containers are there.
func Taken(all []Runner) (taken Resources) {
	for _, r := range all {
		if r.State != Removed {
			taken = Resources{taken.NanoCPUs + r.Size.NanoCPUs, taken.MemoryBytes + r.Size.MemoryBytes, taken.SwapBytes + r.Size.SwapBytes}
		}
	}
	return taken
}

// Free is what the machine has for more runners. It is less than none when the reserve grew while
// runners were at work.
func Free(whole, reserve Resources, all []Runner) Resources {
	return whole.less(reserve).less(Taken(all))
}

// Never says why a runner of this size can never start on this machine, and is
// empty when it can. swap is why the swap of the machine could not be read.
func Never(size, whole, reserve Resources, swap error) string {
	switch {
	case size.NanoCPUs <= 0 || size.MemoryBytes <= 0 || size.SwapBytes < 0:
		return fmt.Sprintf("with the size %+v it takes no place, so nothing would hold it to the room", size)
	case swap != nil && size.SwapBytes > 0:
		return fmt.Sprintf("it asks for swap, and how much this machine has could not be read: %v", swap)
	case swap != nil && reserve.SwapBytes > 0:
		return fmt.Sprintf("the reserve asks for swap, and how much this machine has could not be read: %v", swap)
	}
	room := Free(whole, reserve, nil)
	if size.Fit(room) > 0 {
		return ""
	}
	var over []string
	if size.NanoCPUs > room.NanoCPUs {
		over = append(over, fmt.Sprintf("%s processors, and jobs may have %s", processors(size.NanoCPUs), processors(room.NanoCPUs)))
	}
	if size.MemoryBytes > room.MemoryBytes {
		over = append(over, fmt.Sprintf("%d MiB of memory, and jobs may have %d MiB", up(size.MemoryBytes), down(room.MemoryBytes)))
	}
	if size.SwapBytes > 0 && size.SwapBytes > room.SwapBytes {
		over = append(over, fmt.Sprintf("%d MiB of swap, and jobs may have %d MiB", up(size.SwapBytes), down(room.SwapBytes)))
	}
	return "it takes " + strings.Join(over, "; ")
}

func processors(billionths int64) string {
	return strconv.FormatFloat(float64(max(0, billionths))/1e9, 'f', -1, 64)
}

// up and down give whole MiB, so that what is over never reads as equal.
func up(bytes int64) int64   { return (bytes + 1<<20 - 1) >> 20 }
func down(bytes int64) int64 { return max(0, bytes) >> 20 }

// ReadSwap reads how much swap the machine has from its /proc, since the engine
// does not say it.
func ReadSwap(proc fs.FS) (int64, error) {
	const name = "meminfo"
	text, err := fs.ReadFile(proc, name)
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(text)) {
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[0] != "SwapTotal:" || fields[2] != "kB" {
			continue
		}
		// With 52 bits the bytes fit in an int64.
		kib, err := strconv.ParseUint(fields[1], 10, 52)
		if err != nil {
			return 0, fmt.Errorf("the swap of %s: %w", name, err)
		}
		return int64(kib) << 10, nil
	}
	return 0, fmt.Errorf("%s does not say how much swap there is", name)
}
