// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package probe

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
	"github.com/rhobuild/runpool/v2/internal/netroute"
)

// link is the one interface of a container of the engine, beside loopback.
const link = "eth0"

// everybody is the group of all that hear on a link.
var everybody = netip.MustParseAddr("ff02::1")

// inside is what a probe asks of the container that it is in. A test has one of its own.
type inside struct {
	root   string // where the files of the kernel are
	listen func(ctx context.Context) (ears, error)
	route  func(gateway netip.Addr) error // makes it the default route
	hail   func(ctx context.Context, gateway netip.Addr) error
	// near sends what is for an address to a neighbour.
	near func(to netip.Addr, by string) error
	call func(ctx context.Context, tries []witness.Try, zone string) (sent int, err error)
	ask  func(ctx context.Context, to netip.Addr) (answer, error)
	dial func(ctx context.Context, to string) (reached string, why error)
}

// ears are those of a witness.
type ears interface {
	At() []netip.Addr
	Expect(at []netip.Addr) []witness.Try
	Close(ctx context.Context) (heard map[string]bool, err error)
}

func here() inside {
	return inside{
		root:   "/",
		listen: func(ctx context.Context) (ears, error) { return witness.Listen(ctx, hostnet.Addresses) },
		route:  netroute.Default, hail: hail, near: near, call: witness.Call, ask: ask, dial: dial,
	}
}

// settle gives the probe what a job can give itself, and listens. That it hears itself at its
// addresses shows that it may call from them too.
func (at inside) settle(ctx context.Context) (ears, Place, error) {
	six, err := at.open()
	if err != nil {
		return nil, Place{}, err
	}
	place, err := at.look()
	if err != nil {
		return nil, Place{}, err
	}
	listening, err := at.listen(ctx)
	if err != nil {
		return nil, Place{}, err
	}
	own := listening.At()
	if six != slices.ContainsFunc(own, netip.Addr.Is6) {
		return nil, Place{}, fmt.Errorf("that this container has IPv6 is %t, and it hears itself at %s alone", six, own)
	}
	if six {
		own = append(own, everybody)
	}
	for caller := range place.Tries {
		place.Tries[caller] = listening.Expect(own)
	}
	return listening, place, nil
}

// open switches off what the kernel of the container holds against its neighbours, and says
// whether it has IPv6. From then on it takes a packet whose sender it has no way to, and has an
// address of IPv6 for which it asks no neighbour first. The kernel goes by the higher number of
// the link and of all links, so both are written, but the last one goes to each link by itself.
//
// A link that gets its IPv6 here has an address at once, and asks for it as a new link does. That
// takes two seconds in which nobody may use the address, so a new link has to ask nobody before.
func (at inside) open() (six bool, err error) {
	settings := []string{"ipv4/conf/all/rp_filter", "ipv4/conf/" + link + "/rp_filter"}
	switch _, err := os.Stat(at.setting("ipv6")); {
	case err == nil:
		six = true
		settings = append(settings, "ipv6/conf/all/accept_dad", "ipv6/conf/default/accept_dad")
	case !errors.Is(err, fs.ErrNotExist): // A kernel that has no IPv6 has no such folder.
		return false, err
	}
	if err := at.off(settings...); err != nil || !six {
		return false, err
	}
	if err := at.widen(); err != nil {
		return false, err
	}
	return true, at.off("ipv6/conf/"+link+"/accept_dad", "ipv6/conf/all/disable_ipv6")
}

func (at inside) off(settings ...string) error {
	for _, one := range settings {
		if err := write(at.setting(one), "0"); err != nil {
			return err
		}
	}
	return nil
}

func (at inside) setting(name string) string { return filepath.Join(at.root, "proc/sys/net", name) }

// widen has the link take packets of 1280 bytes, as a job may. The kernel gives no IPv6 to one that
// takes less, as on a machine that goes out by a tunnel, and gives it as soon as the link does.
func (at inside) widen() error {
	_, err := os.Stat(at.setting("ipv6/conf/" + link))
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := write(filepath.Join(at.root, "sys/class/net", link, "mtu"), "1280"); err != nil {
		return fmt.Errorf("%s has no IPv6, which needs packets of 1280 bytes: %w", link, err)
	}
	return nil
}

func write(path, text string) error {
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = file.WriteString(text)
	return errors.Join(err, file.Close())
}

// look reads what the kernel says of the link and of the limits of this container.
func (at inside) look() (p Place, err error) {
	read := func(name string) (string, error) {
		text, err := os.ReadFile(filepath.Join(at.root, "sys", name))
		return strings.TrimSpace(string(text)), err
	}
	parent, err := read("class/net/" + link + "/iflink")
	if err != nil {
		return p, err
	}
	if p.Parent, err = strconv.Atoi(parent); err != nil || p.Parent <= 0 {
		return p, fmt.Errorf("the kernel says that %s hangs from the interface %q", link, parent)
	}
	if p.Hardware, err = read("class/net/" + link + "/address"); err != nil {
		return p, err
	}
	for _, one := range []struct {
		name string
		to   *int64
	}{
		{"cpu.max", &p.Limits.Processors}, {"memory.max", &p.Limits.Memory}, {"memory.swap.max", &p.Limits.Swap}, {"pids.max", &p.Limits.Processes},
	} {
		text, err := read("fs/cgroup/" + one.name)
		if errors.Is(err, fs.ErrNotExist) {
			text, err = "max", nil // Nothing holds it.
		}
		if err == nil {
			*one.to, err = limit(text)
		}
		if err != nil {
			return p, fmt.Errorf("the limit %s: %w", one.name, err)
		}
	}
	return p, nil
}

// limit reads one as the kernel writes it: a number, or the word max for none. That of the
// processors has the time after it of which it is a part, both in millionths of a second.
func limit(text string) (int64, error) {
	most, whole, ofTime := strings.Cut(text, " ")
	if most == "max" {
		return -1, nil
	}
	number, err := strconv.ParseUint(most, 10, 63)
	if err != nil || !ofTime {
		return int64(number), err
	}
	time, err := strconv.ParseUint(whole, 10, 32)
	const processor = 1_000_000_000
	if err == nil && (time == 0 || number > math.MaxInt64/processor) {
		err = fmt.Errorf("%q is no part of a time", text)
	}
	if err != nil {
		return 0, err
	}
	return int64(number*processor) / int64(time), nil
}
