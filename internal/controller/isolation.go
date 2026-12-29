// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/isolation"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

const (
	// checking is how long a check of the machine has once there is room for it.
	checking = 5 * time.Minute
	// identifies is how often the engine is asked whether it is still the one of the start.
	identifies = time.Minute
)

// isolation has the machine checked until it is seen to keep a job in, sooner at first than later. One
// that passed is checked again by the next controller, and an engine that changes brings that.
func (c *controller) isolation(ctx context.Context) {
	for wait := time.Minute; !c.keepsIn(ctx); wait = min(5*wait, 10*time.Minute) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// keepsIn checks the machine once and says what came of it.
func (c *controller) keepsIn(ctx context.Context) (passed bool) {
	as, is := c.choose(ctx)
	if !is {
		return false
	}
	asked := time.Now()
	verdict, err := c.check(ctx, as)
	if ctx.Err() != nil || errors.Is(err, runners.ErrStopped) {
		return false // The stop cut it, and that says nothing of the machine.
	}
	if err != nil {
		c.unchecked(asked, err)
		return false
	}
	c.unseen.over()
	if verdict.Left != nil {
		c.Log.Warn("the check of this machine left something on it, which the next one removes", "error", verdict.Left)
	}
	var failures, reasons []string
	for _, one := range verdict.Failures {
		failures, reasons = append(failures, string(one.Property)), append(reasons, one.Text)
	}
	if len(failures) > 0 {
		c.admission.No(causeIsolation, asked, isolationFailed, textOf(failures, reasons))
		c.writes(ctx, verdict.Unheard, failures)
		return false
	}
	if !c.writes(ctx, verdict.Unheard, nil) { // No job begins meanwhile: that it passed is said after.
		return false
	}
	c.Log.Info("this machine keeps a job in", "unheard", verdict.Unheard)
	c.admission.Yes(causeIsolation, asked, always)
	return true
}

// unchecked says why the machine cannot be checked, which is no verdict: while the last one is a
// failure, that stays what the state shows, with its moment.
func (c *controller) unchecked(asked time.Time, why error) {
	if c.admission.says(causeIsolation, isolationFailed) {
		c.unseen.say(c.Log, "this machine cannot be checked again since it failed", why)
		return
	}
	c.admission.No(causeIsolation, asked, isolationUnchecked, oneLine(why))
}

// writes has the state take a verdict, however long that takes, and says whether it did before ctx ended.
func (c *controller) writes(ctx context.Context, unheard, failures []string) bool {
	for refused := new(trouble); ; {
		err := c.store.Update(ctx, func(tx *state.Tx) error {
			return tx.RecordIsolationCheck(string(c.File.Isolation), unheard, failures)
		})
		if ctx.Err() != nil {
			return false
		}
		if refused.tell(c.Log, "the check of this machine", err); err == nil {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(again):
		}
	}
}

// check waits for the room of the smallest job, as one that is here does. Its gateway follows nobody: it
// ends with the check, and lives by the networks of its start.
func (c *controller) check(ctx context.Context, as place) (verdict isolation.Verdict, err error) {
	least := capsule.Least()
	err = c.pool.Probe(ctx, runners.Trial{
		Profile: as.profile, Image: as.image, Lasts: checking,
		Size: runners.Resources{NanoCPUs: least.Processors, MemoryBytes: least.Memory},
		Run: func(ctx context.Context, r runners.Runner) error {
			defer c.beats.begins("", "the check of this machine").ends()
			by, err := c.networks.Rules(r.Profile)
			if err != nil {
				return err
			}
			verdict, err = c.Check(ctx, c.machine.Maker, as.asks(c.jobs, r.Name, by))
			return err
		},
	})
	return verdict, as.wrong(err)
}

// place is that of the job in whose stead the machine is checked.
type place struct {
	profile string
	image   runners.Image
	outside string // what the job has to reach before it can do anything, with its port
}

func (p place) String() string {
	return fmt.Sprintf("a job of the profile %s, which has to reach %s", p.profile, p.outside)
}

// wrong gives why the machine could not be checked in this place, or nothing with no error.
func (p place) wrong(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("the check stands for %s: %w", p, err)
}

// asks is the check of the machine in this place, by whoever has the instance of these jobs.
func (p place) asks(of *jobs, runner string, by rules) isolation.Asked {
	return isolation.Asked{Outside: p.outside, Job: capsule.Job{
		Instance: of.Instance, Runner: runner, Wall: engine.Wall(of.Isolation),
		Uplink: by.uplink, Reach: by.reach, Limits: engine.Limits{Parent: of.parent()},
	}}
}

// chooser gives that place, by what is known of the images and of the networks.
type chooser struct {
	File  *config.File
	jobs  *jobs
	never func(of config.Profile) string             // why no job of it can begin on this machine, or nothing
	image func(profile string) (runners.Image, bool) // that is in force, though nobody may know yet whether its jobs work there
	find  func(ctx context.Context, of runners.Image) (engine.Image, error)
	rules func(profile string) (rules, error)
}

// choose waits for the place of a job that reaches its server, and gives none once ctx has ended. It looks
// again when a profile gets its image, and each minute, since a name or a network may change.
func (c *controller) choose(ctx context.Context) (place, bool) {
	expected := func(profile string) (runners.Image, bool) {
		of, is := c.images.Expected(profile)
		return runners.Image(of), is
	}
	never := func(of config.Profile) string { return c.Never(c.facts, of) }
	for {
		asked := time.Now()
		as, err := chooser{File: c.File, jobs: c.jobs, never: never, image: expected, find: c.find, rules: c.networks.Rules}.reaches(ctx)
		switch {
		case ctx.Err() != nil:
			return as, false
		case err != nil:
			c.unchecked(asked, err)
		case as.profile != "":
			return as, true
		}
		select {
		case <-ctx.Done():
		case <-c.imaged:
		case <-time.After(time.Minute):
		}
	}
}

// reaches gives the place of a job at the first server of the file that some job reaches: that of the
// smallest profile that goes there by itself or, with none, of the smallest that goes by a proxy. When no
// job reaches its server, the error says why of each profile that has an image. While none has one no job
// could begin either, and it gives nothing. A profile whose files are wrong, or that is too large for the
// machine, counts as one with no image also before the check of that has found it.
func (c chooser) reaches(ctx context.Context) (place, error) {
	var hosts []string
	serves := map[string][]string{}
	for _, t := range c.File.Targets {
		for _, at := range t.URLs {
			if serves[at.Host] == nil {
				hosts = append(hosts, at.Host)
			}
			serves[at.Host] = append(serves[at.Host], t.Profiles...)
		}
	}
	var closed []error
	for _, host := range hosts {
		server, proxied := host, place{}
		if _, _, err := net.SplitHostPort(host); err != nil {
			server += ":443"
		}
		for _, p := range smallest(c.File.Profiles) {
			image, has := c.image(p.Name)
			if !has || !slices.Contains(serves[host], p.Name) || c.jobs.Wrong(p.Name) != nil || c.never(p) != "" {
				continue
			}
			switch to, err := c.goesTo(ctx, p.Name, image, server); {
			case err != nil:
				closed = append(closed, fmt.Errorf("the profile %s: %w", p.Name, err))
			case to == server:
				return place{p.Name, image, to}, nil
			case proxied.profile == "":
				proxied = place{p.Name, image, to}
			}
		}
		if proxied.profile != "" {
			return proxied, nil
		}
	}
	return place{}, errors.Join(closed...)
}

// goesTo gives where the jobs of a profile go first on their way to a server: to it, or to a proxy. It is
// an error when they may not. A server that GitHub runs is on no private network, and is not looked for.
func (c chooser) goesTo(ctx context.Context, profile string, image runners.Image, server string) (string, error) {
	made, err := c.find(ctx, image)
	if err != nil {
		return "", err
	}
	of, _ := c.jobs.of(profile)
	to := cmp.Or(proxyOf(protocol.Order{Variables: made.Variables, Overrides: of.variables}.AllVariables(), server), server)
	host, _, err := net.SplitHostPort(to)
	if err != nil || address.GitHubRuns(host) {
		return to, err
	}
	by, err := c.rules(profile)
	if err != nil {
		return "", err
	}
	at, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(at, func(one netip.Addr) bool { return by.reach.Allows(one.Unmap()) }) {
		return "", fmt.Errorf("%s is closed to its jobs, and allowPrivateCIDRs does not open it", to)
	}
	return to, nil
}

// proxyOf gives the proxy by which the runner of a job goes to a server, by the variables of the job, or
// nothing when it goes by itself. Of two names of one variable the runner takes the one in lower case. The
// rest of what they say, which may be a password, is left out.
func proxyOf(variables []string, server string) string {
	is := map[string]string{}
	for _, one := range variables {
		name, value, _ := strings.Cut(one, "=")
		is[name] = value
	}
	by := strings.TrimSpace(cmp.Or(is["https_proxy"], is["HTTPS_PROXY"]))
	if by == "" || passesBy(cmp.Or(is["no_proxy"], is["NO_PROXY"]), server) {
		return ""
	}
	proxy, err := url.Parse(by)
	if err != nil || proxy.Host == "" {
		proxy, err = url.Parse("http://" + by)
	}
	if err != nil {
		return ""
	}
	ports := map[string]string{"http": "80", "https": "443"}
	return net.JoinHostPort(proxy.Hostname(), cmp.Or(proxy.Port(), ports[proxy.Scheme], "1080"))
}

// passesBy says whether no_proxy has the runner go to a server with no proxy. The runner has a rule of its
// own for it, in RunnerWebProxy.cs of actions/runner, and curl and Go have others: a name is also of all
// that is below it, and an address, a range or a name after a star is of nothing.
func passesBy(noProxy, server string) bool {
	host, port, err := net.SplitHostPort(strings.ToLower(server))
	if err != nil {
		return false
	}
	for one := range strings.SplitSeq(strings.ToLower(noProxy), ",") {
		name, at, _ := strings.Cut(strings.TrimSpace(one), ":")
		if name == "*" {
			return true
		}
		if _, err := netip.ParseAddr(name); err == nil || name == "" || at != "" && at != port {
			continue
		}
		if name == host || strings.HasSuffix(host, "."+strings.TrimPrefix(name, ".")) {
			return true
		}
	}
	return false
}

// staysTheSame ends this controller in order once its engine says something else of itself or of its
// machine than at the start. The size of the machine, the images that passed and this check go by that, and
// the next controller finds each of them again. The jobs that run go on. An engine that does not answer is
// not another one.
func (c *controller) staysTheSame(ctx context.Context) {
	passed := c.beats.begins("", "the look at the engine").passed
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(identifies):
		}
		asked := time.Now()
		limited, enough := context.WithTimeout(ctx, answers)
		facts, err := c.Engine.Facts(limited)
		enough()
		passed(nil)
		if other := unlike(c.facts, facts); err == nil && other != "" {
			err := fmt.Errorf("the container engine or its machine is not what it was, so the next start checks the machine again: %s", other)
			c.admission.No(causeIsolation, asked, isolationUnchecked, err.Error())
			c.other <- err
			return
		}
	}
}

// unlike names all in which an engine or its machine is not as it was, in the words of an operator, or
// nothing. Supported, Floor and Walls come from the others, and a controller does nothing by the Folder.
//
// A virtual machine may give memory back to its host and take it again at any moment, a page at a time. So
// its memory counts only once it is a tenth more or less.
func unlike(was, is engine.Facts) string {
	if (max(was.Memory, is.Memory)-min(was.Memory, is.Memory))*10 < was.Memory {
		is.Memory = was.Memory
	}
	set := map[bool]string{true: "on", false: "off"}
	var all []string
	for _, one := range []struct{ what, was, is string }{
		{"its name", was.Name, is.Name},
		{"its version", was.Version, is.Version},
		{"its ID", was.ID, is.ID},
		{"its firewall backend", was.Firewall, is.Firewall},
		{"live-restore", set[was.Outlives], set[is.Outlives]},
		{"rootless mode", set[was.Rootless], set[is.Rootless]},
		{"userns-remap", set[was.Remapped], set[is.Remapped]},
		{"the kernel", was.Kernel, is.Kernel},
		{"the architecture", was.Architecture, is.Architecture},
		{"the version of cgroups", fmt.Sprint(was.Cgroups), fmt.Sprint(is.Cgroups)},
		{"the number of processors", fmt.Sprint(was.Processors / engine.Processor), fmt.Sprint(is.Processors / engine.Processor)},
		{"the memory", size(was.Memory), size(is.Memory)},
	} {
		if one.was != one.is {
			all = append(all, fmt.Sprintf("%s was %s and is %s", one.what, cmp.Or(one.was, "none"), cmp.Or(one.is, "none")))
		}
	}
	return strings.Join(all, "; ")
}
