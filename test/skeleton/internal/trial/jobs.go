// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/hostnet"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/machine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

// steps is the first job: GitHub's unchanged image, the whole fixed set, and
// what the controller's own network lets it do.
func (t *Trial) steps(ctx context.Context) error {
	address, err := mainAddress(ctx)
	if err != nil {
		return err
	}
	links, err := t.links(ctx)
	if err != nil {
		return err
	}
	r, err := t.start(ctx, controller.Task{
		Name: "steps", Image: runnerImage, Lane: lane, Watch: true, Patience: 300, Limit: 45 * 60,
		// Port 22 is nothing special: every port of the machine is closed.
		Plan: t.plan(job.Steps, netip.AddrPortFrom(address, 22).String()),
	}, unlessStopped)
	if err != nil {
		return err
	}
	heard, newsErr := t.news(ctx, r)
	events, err := r.finish(ctx)
	failures := []error{err, t.line(result.Of(result.News, heard, newsErr))}
	for _, line := range journalLines(events, address, links) {
		failures = append(failures, t.line(line))
	}
	return errors.Join(append(failures, t.evidence(r))...)
}

// again is a second job with the cache of the first.
func (t *Trial) again(ctx context.Context) error {
	r, err := t.start(ctx, controller.Task{
		Name: "again", Image: runnerImage, Lane: lane, Patience: 300, Limit: 15 * 60, Plan: t.plan(job.Again, ""),
	}, unlessStopped)
	if err != nil {
		return err
	}
	events, err := r.finish(ctx)
	if _, endErr := jobEnded(events); endErr != nil {
		err = errors.Join(err, fmt.Errorf("the second job: %w", endErr))
	}
	return errors.Join(err, t.evidence(r))
}

// evidence takes the lines that a job left in its lane, and leaves none for
// the next job to be taken for its own.
func (t *Trial) evidence(r *running) error {
	path := filepath.Join(r.lane, job.EvidenceFile)
	lines, err := result.Read[result.Line](path)
	if err != nil {
		return fmt.Errorf("the evidence of %s: %w", r.name, err)
	}
	failures := []error{copyFile(path, filepath.Join(t.Output, r.name, job.EvidenceFile)), os.Remove(path)}
	for _, line := range lines {
		failures = append(failures, t.line(line))
	}
	return errors.Join(failures...)
}

// mainAddress is the address by which the machine goes to the internet. No
// packet is sent to know it.
func mainAddress(ctx context.Context) (netip.Addr, error) {
	line, err := new(net.Dialer).DialContext(ctx, "udp4", "1.1.1.1:53")
	if err != nil {
		return netip.Addr{}, err
	}
	defer func() { _ = line.Close() }() // Nothing was sent.
	address, err := netip.ParseAddrPort(line.LocalAddr().String())
	return address.Addr(), err
}

// links asks the machine's own program for the interfaces, so that the
// controller's reading is compared with that of another program.
func (t *Trial) links(ctx context.Context) ([]hostnet.Link, error) {
	text, err := t.quiet().Do(ctx, "ip", "-json", "address", "show")
	if err != nil {
		return nil, err
	}
	return readLinks([]byte(text))
}

func readLinks(text []byte) ([]hostnet.Link, error) {
	var found []struct {
		Name      string `json:"ifname"`
		Addresses []struct {
			Local netip.Addr `json:"local"`
			Bits  int        `json:"prefixlen"`
		} `json:"addr_info"`
	}
	if err := json.Unmarshal(text, &found); err != nil { //nolint:forbidigo // `ip` tells much more of each link
		return nil, fmt.Errorf("the links of the machine: %w", err)
	}
	links := make([]hostnet.Link, 0, len(found))
	for _, one := range found {
		link := hostnet.Link{Name: one.Name}
		for _, address := range one.Addresses {
			link.Addresses = append(link.Addresses, netip.PrefixFrom(address.Local, address.Bits))
		}
		links = append(links, link)
	}
	hostnet.Sort(links)
	return links, nil
}

// The link that comes and goes, for the controller to hear.
const (
	newsLink    = "skeleton-news"
	newsAddress = "10.203.0.1/32"
	newsTimes   = 3
	// newsTime is so much less than the minute after which the controller
	// reads again by itself that it cannot find all the changes that way.
	newsTime = 5 * time.Second
)

// news adds and removes a link some times, and asks that the journal tells
// each change soon after.
func (t *Trial) news(ctx context.Context, r *running) (string, error) {
	first := func(events []controller.Event) bool {
		_, ok := controller.Find(events, controller.Networks)
		return ok
	}
	if _, err := r.until(ctx, "the first reading of the networks", first); err != nil {
		return "", fmt.Errorf("%w: %w", result.ErrNoControl, err)
	}
	var slowest time.Duration
	for range newsTimes {
		for _, there := range []bool{true, false} {
			if err := t.changeLink(ctx, there); err != nil {
				return "", err
			}
			began := time.Now()
			for {
				events, err := r.events()
				if err != nil {
					return "", err
				}
				if lastHas(events, there) {
					break
				}
				if time.Since(began) > newsTime {
					return "", fmt.Errorf("%s after a change of a link the controller did not know it", newsTime)
				}
				if err := machine.Pause(ctx, 20*time.Millisecond); err != nil {
					return "", err
				}
			}
			slowest = max(slowest, time.Since(began))
		}
	}
	return fmt.Sprintf("%d changes heard, the slowest after %s", 2*newsTimes, slowest.Round(time.Millisecond)), nil
}

func (t *Trial) changeLink(ctx context.Context, there bool) error {
	if !there {
		_, err := t.Do(ctx, "ip", "link", "delete", newsLink)
		return err
	}
	if _, err := t.Do(ctx, "ip", "link", "add", newsLink, "type", "dummy"); err != nil {
		return err
	}
	_, err := t.Do(ctx, "ip", "address", "add", newsAddress, "dev", newsLink)
	return err
}

// lastHas says whether the last reading of the networks has the link with its
// address, or has no such link.
func lastHas(events []controller.Event, there bool) bool {
	for _, event := range slices.Backward(events) {
		if event.What != controller.Networks {
			continue
		}
		at := slices.IndexFunc(event.Links, func(link hostnet.Link) bool { return link.Name == newsLink })
		if !there {
			return at < 0
		}
		return at >= 0 && slices.Contains(event.Links[at].Addresses, netip.MustParsePrefix(newsAddress))
	}
	return false
}
