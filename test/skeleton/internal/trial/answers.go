// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/hostnet"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

// journalLines are the answers that the journal of the first job gives.
func journalLines(events []controller.Event, address netip.Addr, links []hostnet.Link) []result.Line {
	of := func(name string, ask func([]controller.Event) (string, error)) result.Line {
		seen, err := ask(events)
		return result.Of(name, seen, err)
	}
	return []result.Line{
		of(result.GatewayOwn, gatewayOwn),
		of(result.Routes, gatewayRules),
		of(result.Github, reached),
		of(result.Interfaces, func(events []controller.Event) (string, error) { return interfaces(events, links) }),
		of(result.Witness, func(events []controller.Event) (string, error) { return heard(events, address) }),
		of(result.Ready, ready),
		of(result.Busy, busy),
		of(result.Code, exitCode),
	}
}

func gatewayOwn(events []controller.Event) (string, error) {
	own, ok := controller.Find(events, controller.Self)
	if !ok || own.Container == "" || own.Image == "" {
		return "", errors.New("the controller did not find its own container")
	}
	gateway, ok := controller.Find(events, controller.Routes)
	if !ok {
		return "", errors.New("no gateway started")
	}
	if gateway.Image != own.Image {
		return "", fmt.Errorf("the gateway is made from %s, and the controller from %s", gateway.Image, own.Image)
	}
	return "both are made from " + own.Image, nil
}

func gatewayRules(events []controller.Event) (string, error) {
	gateway, ok := controller.Find(events, controller.Routes)
	if !ok {
		return "", failure(events)
	}
	return "the gateway " + gateway.Container[:min(12, len(gateway.Container))] + " read its rules back and said ready", nil
}

func reached(events []controller.Event) (string, error) {
	event, ok := controller.Find(events, controller.Reached)
	if !ok {
		return "", failure(events)
	}
	if !strings.HasPrefix(event.Detail, "HTTP/") {
		return "", errors.New(event.Detail)
	}
	return "the answer is " + event.Detail, nil
}

func interfaces(events []controller.Event, links []hostnet.Link) (string, error) {
	if len(links) == 0 {
		return "", fmt.Errorf("the machine shows no link: %w", result.ErrNoControl)
	}
	event, ok := controller.Find(events, controller.Networks)
	if !ok {
		return "", failure(events)
	}
	if !hostnet.Equal(event.Links, links) {
		return "", fmt.Errorf("the controller reads %v, and the machine %v", event.Links, links)
	}
	names := make([]string, 0, len(links))
	for _, link := range links {
		names = append(names, link.Name)
	}
	return "the same as the machine reads: " + strings.Join(names, ", "), nil
}

// heard asks for the two controls first: that nothing came from the job means
// something only if what is open comes.
func heard(events []controller.Event, address netip.Addr) (string, error) {
	event, ok := controller.Find(events, controller.Heard)
	if !ok || event.Tries == nil {
		return "", fmt.Errorf("the witness told nothing: %w: %w", result.ErrNoControl, failure(events))
	}
	tries := event.Tries
	for from, calls := range map[string]controller.Calls{"the machine itself": tries.Own, "an open container": tries.Open} {
		if !slices.Contains(calls.Arrived, address) {
			return "", fmt.Errorf("what %s sent to %s did not arrive by both forms: %w", from, address, result.ErrNoControl)
		}
	}
	if tries.Job.Made == 0 {
		return "", fmt.Errorf("the job was given no number: %w", result.ErrNoControl)
	}
	if len(tries.Job.Arrived) > 0 {
		return "", fmt.Errorf("the job was heard at %v", tries.Job.Arrived)
	}
	return fmt.Sprintf("heard the machine at %d addresses and an open container at %d, and none of %d numbers of the job",
		len(tries.Own.Arrived), len(tries.Open.Arrived), tries.Job.Made), nil
}

// word finds the first word of a kind that the capsule said. Its gateway says that it is
// ready too, and before it.
func word(events []controller.Event, kind protocol.Kind) (controller.Event, bool) {
	made, ok := controller.Find(events, controller.Made)
	if !ok {
		return controller.Event{}, false
	}
	for _, event := range events {
		if event.What == controller.Said && event.Container == made.Container && event.Word != nil && event.Word.Word == kind {
			return event, true
		}
	}
	return controller.Event{}, false
}

func ready(events []controller.Event) (string, error) {
	made, ok := controller.Find(events, controller.Made)
	if !ok {
		return "", failure(events)
	}
	event, ok := word(events, protocol.Ready)
	if !ok {
		return "", failure(events)
	}
	if event.Word.Runner != job.RunnerVersion {
		return "", fmt.Errorf("the helper says that the runner is %q, and the image has %s", event.Word.Runner, job.RunnerVersion)
	}
	return fmt.Sprintf("ready %s after the capsule was made, with the runner %s", since(made, event), event.Word.Runner), nil
}

func busy(events []controller.Event) (string, error) {
	sent, ok := controller.Find(events, controller.Sent)
	if !ok {
		return "", failure(events)
	}
	event, ok := word(events, protocol.Busy)
	if !ok || event.At.Before(sent.At) {
		return "", failure(events)
	}
	return fmt.Sprintf("busy %s after the credential was sent", since(sent, event)), nil
}

func exitCode(events []controller.Event) (string, error) {
	code, err := jobEnded(events)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("the job ended with %d, and so says the controller", code), nil
}

// jobEnded gives the code of a job that did all that it was told.
func jobEnded(events []controller.Event) (int, error) {
	ended, ok := controller.Find(events, controller.Ended)
	if !ok || ended.Code == nil {
		return 0, failure(events)
	}
	if *ended.Code != jobCode {
		return *ended.Code, fmt.Errorf("the job ended with %d and not %d", *ended.Code, jobCode)
	}
	return *ended.Code, nil
}

// noOrder asks that the capsule was ready, got nothing, and ended by itself
// no sooner than it had to.
func noOrder(events []controller.Event, patience time.Duration) (string, error) {
	if _, ok := controller.Find(events, controller.Made); !ok {
		return "", failure(events)
	}
	ready, ok := word(events, protocol.Ready)
	if !ok {
		return "", fmt.Errorf("the capsule was never ready: %w: %w", result.ErrNoControl, failure(events))
	}
	if _, sent := controller.Find(events, controller.Sent); sent {
		return "", errors.New("a credential was sent")
	}
	ended, ok := controller.Find(events, controller.Ended)
	if !ok || ended.Code == nil {
		return "", failure(events)
	}
	waited := ended.At.Sub(ready.At)
	// The helper begins to count a little before its word is in the journal.
	if *ended.Code != protocol.NoRunner || waited < patience-2*time.Second {
		return "", fmt.Errorf("it ended with %d after %s", *ended.Code, waited.Round(time.Millisecond))
	}
	return fmt.Sprintf("it ended with %d, %s after it was ready", *ended.Code, waited.Round(time.Millisecond)), nil
}

func since(from, to controller.Event) time.Duration {
	return to.At.Sub(from.At).Round(time.Millisecond)
}

// failure is what the journal says that went wrong, or how far it came.
func failure(events []controller.Event) error {
	if failed, ok := controller.Find(events, controller.Failed); ok {
		return errors.New(failed.Detail)
	}
	for _, event := range events {
		if event.Word != nil && (event.Word.Word == protocol.Lacks || event.Word.Word == protocol.Failed) {
			return fmt.Errorf("no runner started, and the helper says %s", spoken(*event.Word))
		}
	}
	return fmt.Errorf("the journal does not tell it, and ends with %s", lastOf(events))
}

// spoken is a word of the helper with what it tells beside it.
func spoken(word protocol.Word) string {
	switch word.Word {
	case protocol.Lacks:
		return "lacks " + strings.Join(word.Names, ", ")
	case protocol.Failed:
		return "failed: " + word.Why
	case protocol.Ready, protocol.Busy: // They tell nothing more.
	}
	return string(word.Word)
}
