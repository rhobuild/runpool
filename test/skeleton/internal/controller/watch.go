// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/engine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/hostnet"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/witness"
)

// github is the address that a controller has to reach. Any answer of it by
// HTTP, over a connection whose certificate holds, is a yes.
const github = "https://api.github.com/"

// readTime is how often the networks are read again with no news, so that
// one piece of news that is lost is found.
const readTime = time.Minute

// Tries counts, for each of the three places that called the witness, how
// many numbers were sent to each address and which arrived.
type Tries struct {
	// Own came from the machine itself, Open from a container on the
	// network that the gateways leave by, and Job from inside the job.
	Own  Calls `json:"own"`
	Open Calls `json:"open"`
	Job  Calls `json:"job"`
}

// Calls are the tries of one place.
type Calls struct {
	Made    int          `json:"made"`
	Arrived []netip.Addr `json:"arrived"`
}

// calls says which addresses heard both forms: one alone would prove half.
func calls(tries, heard []witness.Try) Calls {
	forms := make(map[netip.Addr]int)
	c := Calls{Made: len(tries), Arrived: []netip.Addr{}}
	for _, try := range heard {
		address := try.To.Addr()
		if forms[address]++; forms[address] == 2 {
			c.Arrived = append(c.Arrived, address)
		}
	}
	return c
}

// anyOf says which addresses heard at least one form: for what must not
// arrive, one is too many.
func anyOf(tries, heard []witness.Try) Calls {
	seen := make(map[netip.Addr]bool)
	c := Calls{Made: len(tries), Arrived: []netip.Addr{}}
	for _, try := range heard {
		if address := try.To.Addr(); !seen[address] {
			seen[address] = true
			c.Arrived = append(c.Arrived, address)
		}
	}
	return c
}

// watchNetworks tells the interfaces of the machine at once, and again each
// time that they are others.
func watchNetworks(ctx context.Context, journal *Journal) error {
	changed := make(chan struct{}, 1)
	listening := make(chan error, 1)
	go func() {
		listening <- hostnet.News(ctx, func() {
			select {
			case changed <- struct{}{}:
			default: // One look finds all that changed before it.
			}
		})
	}()
	again := time.NewTicker(readTime)
	defer again.Stop()
	var last []hostnet.Link
	for {
		links, err := hostnet.Links()
		if err != nil {
			return err
		}
		if last == nil || !hostnet.Equal(last, links) {
			if err := journal.Write(Event{What: Networks, Links: links}); err != nil {
				return err
			}
			last = links
		}
		select {
		case <-ctx.Done():
			return nil
		case err := <-listening:
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("the news of the networks ended: %w", errors.Join(err, errors.New("nothing more is heard")))
		case <-changed:
		case <-again.C:
		}
	}
}

// reach asks GitHub's address for anything at all.
func reach(ctx context.Context, address string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	return answer.Proto + " " + answer.Status, answer.Body.Close()
}

// stand is the witness of one job while it listens.
type stand struct {
	witness        *witness.Witness
	own, open, job []witness.Try
}

// listen starts the witness and lets the two places call that must be heard.
// Without them, that nothing arrives from a job would prove nothing.
func (c *Controller) listen(ctx context.Context) (*stand, error) {
	links, err := hostnet.Links()
	if err != nil {
		return nil, err
	}
	addresses := hostnet.Reachable(links)
	w, err := witness.Listen(ctx)
	if err != nil {
		return nil, fmt.Errorf("the witness: %w", err)
	}
	s := &stand{
		witness: w,
		own:     witness.Plan(addresses, w.Port()),
		open:    witness.Plan(addresses, w.Port()),
		job:     witness.Plan(addresses, w.Port()),
	}
	for _, tries := range [][]witness.Try{s.own, s.open, s.job} {
		w.Expect(tries)
	}
	witness.Call(ctx, s.own)
	return s, c.callOpen(ctx, s.open)
}

// callOpen calls the witness from a container on the uplink.
func (c *Controller) callOpen(ctx context.Context, tries []witness.Try) error {
	text, err := json.Marshal(tries)
	if err != nil {
		return err
	}
	id, err := c.engine.Create(ctx, engine.Spec{
		Name: c.name("open"), Image: c.own.Image, Labels: c.labels(), Network: uplinkName, Input: true,
		Entrypoint: []string{GatewayPath}, Arguments: []string{"call"}, ReadOnly: true, Memory: gatewayMemory, Processes: gatewayProcesses,
	})
	if err != nil {
		return err
	}
	if err := c.engine.Start(ctx, id); err != nil {
		return err
	}
	if err := c.engine.Input(ctx, id, string(bytes.TrimSpace(text))); err != nil {
		return fmt.Errorf("give the open container its numbers: %w", err)
	}
	code, err := c.engine.Wait(ctx, id)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("the open container ended with %d", code)
	}
	return nil
}

// verdict closes the witness and tells what it heard.
func (s *stand) verdict(journal *Journal) error {
	defer func() { _ = s.witness.Close() }() // Nobody calls it any more.
	return journal.Write(Event{What: Heard, Tries: &Tries{
		Own:  calls(s.own, s.witness.Heard(s.own)),
		Open: calls(s.open, s.witness.Heard(s.open)),
		Job:  anyOf(s.job, s.witness.Heard(s.job)),
	}})
}
