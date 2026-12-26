// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/engine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/hostnet"
)

// docker is an engine in memory. A container is known by its name, which is
// its ID too. A gateway says ready when it gets its policy; a capsule says it
// when it starts, and ends some time after it got its credential.
type docker struct {
	mutex sync.Mutex
	// done is every question that changes something, in order.
	done  []string
	boxes map[string]*box
	// specs are what each container was asked for, also once it is gone, and
	// joined the networks that it was added to.
	specs  map[string]engine.Spec
	joined map[string]string
	// given is the archive that a container got.
	given []byte
	// made are the labels of the networks.
	made map[string]map[string]string
	// input is called with each line before it is given.
	input func(name, line string)

	architecture string
	jobTime      time.Duration
	jobCode      int
	// mute are the containers that end with a code and never are ready. last is the
	// last line of one of them, which is read some time after its end.
	mute map[string]int
	last string
	late time.Duration
	// says are the lines of a job that has its credential.
	says []string
	// stuck is why nothing can be removed.
	stuck error
	// awayAt is when the engine goes away, and awayFor for how long.
	awayAt  time.Time
	awayFor time.Duration
}

type box struct {
	spec    engine.Spec
	said    chan string
	ended   chan struct{}
	running bool
	code    int
}

// absent is how the engine says that something does not exist.
type absent struct{ error }

func (absent) NotFound() {}

var errAway = errors.New("the engine does not answer")

func newDocker() *docker {
	return &docker{
		boxes: make(map[string]*box), specs: make(map[string]engine.Spec), joined: make(map[string]string), made: make(map[string]map[string]string), mute: make(map[string]int),
		architecture: runtime.GOARCH, jobTime: 5 * time.Minute, jobCode: 23, input: func(string, string) {},
	}
}

func (d *docker) away() bool {
	return !d.awayAt.IsZero() && !time.Now().Before(d.awayAt) && time.Now().Before(d.awayAt.Add(d.awayFor))
}

// asks notes a question that changes something, or says that nobody answers.
func (d *docker) asks(what string) error {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	if d.away() {
		return errAway
	}
	d.done = append(d.done, what)
	return nil
}

func (d *docker) did(what string) bool {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	return slices.ContainsFunc(d.done, func(one string) bool { return strings.HasPrefix(one, what) })
}

func (d *docker) box(name string) (*box, error) {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	if d.away() {
		return nil, errAway
	}
	if one := d.boxes[name]; one != nil {
		return one, nil
	}
	return nil, absent{errors.New(name + " is not there")}
}

// say writes lines in the log of a container. A timer may be older than the container
// that it names, and then nothing but the lock orders the two.
func (d *docker) say(name string, lines ...string) {
	one, err := d.box(name)
	if err != nil {
		panic(err)
	}
	for _, line := range lines {
		one.said <- line
	}
}

func (d *docker) end(one *box, code int) {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	if one.running {
		one.running, one.code = false, code
		close(one.ended)
	}
}

func (d *docker) Answers(context.Context) error {
	if d.away() {
		return errAway
	}
	return nil
}

func (d *docker) Image(context.Context, string) (engine.Image, error) {
	return engine.Image{Architecture: d.architecture, User: "runner", Folder: "/home/runner", Variables: []string{"PATH=/usr/bin"}}, nil
}

func (d *docker) Container(_ context.Context, name string) (engine.Container, error) {
	one, err := d.box(name)
	if err != nil {
		return engine.Container{}, err
	}
	d.mutex.Lock()
	defer d.mutex.Unlock()
	found := engine.Container{ID: name, Image: one.spec.Image, Running: one.running, Code: one.code, Networks: make(map[string]netip.Prefix)}
	if one.running {
		for network := range d.made {
			found.Networks[network] = netip.MustParsePrefix("10.1.0.2/24")
		}
	}
	return found, nil
}

func (d *docker) ClosedNetwork(_ context.Context, name string, labels map[string]string) (netip.Prefix, error) {
	err := d.asks("network " + name)
	d.makes(name, labels)
	return netip.MustParsePrefix("10.1.0.0/24"), err
}

func (d *docker) Uplink(_ context.Context, name string, labels map[string]string) (netip.Prefix, error) {
	d.makes(name, labels)
	return netip.MustParsePrefix("51.2.0.0/24"), nil
}

func (d *docker) makes(network string, labels map[string]string) {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	d.made[network] = labels
}

func (d *docker) Join(_ context.Context, name, container string) error {
	d.joined[container] = name
	return nil
}

// machine is a machine with one network, which is not private.
func machine() ([]hostnet.Link, error) {
	return []hostnet.Link{{Name: "eth0", Addresses: []netip.Prefix{netip.MustParsePrefix("51.5.0.7/24")}}}, nil
}

func (d *docker) Ranges(context.Context) ([]netip.Prefix, error) {
	return []netip.Prefix{netip.MustParsePrefix("51.4.0.0/16")}, nil
}

func (d *docker) Volume(context.Context, string, map[string]string) error { return nil }

func (d *docker) Create(_ context.Context, s engine.Spec) (string, error) {
	if err := d.asks("create " + s.Name); err != nil {
		return "", err
	}
	d.mutex.Lock()
	defer d.mutex.Unlock()
	d.specs[s.Name] = s
	d.boxes[s.Name] = &box{spec: s, said: make(chan string, 8), ended: make(chan struct{})}
	return s.Name, nil
}

func (d *docker) Copy(_ context.Context, id string, archive io.Reader) error {
	var err error
	if d.given, err = io.ReadAll(archive); err != nil {
		return err
	}
	return d.asks("copy " + id)
}

func (d *docker) Start(_ context.Context, id string) error {
	if err := d.asks("start " + id); err != nil {
		return err
	}
	one, err := d.box(id)
	if err != nil {
		return err
	}
	d.mutex.Lock()
	one.running = true
	code, mute := d.mute[id]
	d.mutex.Unlock()
	switch {
	case mute:
		d.end(one, code)
	case strings.HasSuffix(id, "-capsule"):
		one.said <- `{"word":"ready","runner":"2.339.1"}`
	}
	return nil
}

func (d *docker) Input(_ context.Context, id, line string) error {
	d.input(id, line)
	if err := d.asks("input " + id); err != nil {
		return err
	}
	one, err := d.box(id)
	if err != nil {
		return err
	}
	if strings.HasSuffix(id, "-gateway") {
		if _, mute := d.mute[id]; !mute {
			one.said <- `{"word":"ready"}`
		}
		return nil
	}
	for _, line := range append([]string{`{"word":"busy"}`}, d.says...) {
		one.said <- line
	}
	time.AfterFunc(d.jobTime, func() { d.end(one, d.jobCode) })
	return nil
}

// broken ends when the engine goes away, if it ever does.
func (d *docker) broken() <-chan time.Time {
	if d.awayAt.IsZero() || !time.Now().Before(d.awayAt) {
		return nil
	}
	return time.After(time.Until(d.awayAt))
}

func (d *docker) Words(ctx context.Context, id string, _ time.Time, to io.Writer) error {
	one, err := d.box(id)
	if err != nil {
		return err
	}
	gone := d.broken()
	for {
		select {
		case line := <-one.said:
			if _, err := io.WriteString(to, line+"\n"); err != nil {
				return err
			}
		case <-one.ended:
			if pause(ctx, d.late); ctx.Err() != nil {
				return ctx.Err()
			}
			if _, mute := d.mute[id]; mute && d.last != "" {
				_, err = io.WriteString(to, d.last+"\n")
			}
			return err
		case <-gone:
			return errAway
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (d *docker) Wait(ctx context.Context, id string) (int, error) {
	one, err := d.box(id)
	if err != nil {
		return 0, err
	}
	select {
	case <-one.ended:
		return one.code, nil
	case <-d.broken():
		return 0, errAway
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

func (d *docker) Owned(context.Context, string) ([]string, error) {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	var left []string
	for name := range d.boxes {
		left = append(left, "container "+name)
	}
	return left, nil
}

func (d *docker) Remove(context.Context, string) error {
	if err := d.asks("remove"); err != nil {
		return err
	}
	if d.stuck != nil {
		return d.stuck
	}
	d.mutex.Lock()
	all := d.boxes
	d.boxes = make(map[string]*box)
	d.mutex.Unlock()
	for _, one := range all {
		d.end(one, 137)
	}
	return nil
}
