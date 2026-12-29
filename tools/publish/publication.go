// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"

	v1 "github.com/google/go-containerregistry/pkg/v1"
)

// publication is one release, and where it goes.
type publication struct {
	version  string // as its tag, v2.0.0
	commit   string // of the run
	workflow string // that runs, as OWNER/NAME/PATH@REF
	text     string // of the changelog
	digest   string // of the image
	image    v1.ImageIndex
	files    []file
	github   github
	registry registry
	page     string // of the release, once it is published
	say      func(string)
}

// form is that of a version. The tag of an image has no place for the + of a build.
var form = regexp.MustCompile(`^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z.-]+)?$`)

// publish reads all that is on this machine before it asks anything of a service.
func (a asked) publish(ctx context.Context, transport http.RoundTripper, out io.Writer) (err error) {
	if !form.MatchString(a.version) {
		return fmt.Errorf("the version is %q, and it has to be as v2.0.0 or v2.0.0-rc.1", a.version)
	}
	p := &publication{
		version: a.version, commit: a.commit, workflow: a.workflow, digest: a.digest,
		say: func(what string) { _, _ = fmt.Fprintln(out, what) },
	}
	changelog, err := os.ReadFile(a.changelog)
	if err != nil {
		return err
	}
	if p.text, err = section(string(changelog), a.version, a.repository); err != nil {
		return fmt.Errorf("%s: %w", a.changelog, err)
	}
	if p.files, err = filesOf(a.files); err != nil {
		return err
	}
	folder, err := os.MkdirTemp(a.temporaries, "layout-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(folder)) }()
	if p.image, err = open(a.layout, folder, a.digest); err != nil {
		return fmt.Errorf("the image at %s: %w", a.layout, err)
	}
	p.github = github{client: &http.Client{Transport: transport, CheckRedirect: stay}, credential: a.credential, repository: a.repository}
	if p.registry, err = registryOf(a, transport); err != nil {
		return err
	}
	switch a.verb {
	case "image":
		return p.begin(ctx, a)
	case "release":
		return p.end(ctx)
	}
	return p.rehearse(ctx)
}

// steps are those of a release, in their order. What everybody sees comes last: nobody
// outside reads a draft, and a release that is published takes no file more, so
// nothing may be left to do after it.
func (p *publication) steps() []step {
	reference := p.registry.name.Digest(p.digest).String()
	return []step{
		{"the tag of the version", "wait for whoever owns the release to make it: " + p.tagCommand(), p.tagged, p.lacksTag},
		{"the image", "push " + reference, p.pushed, p.push},
		{"the attestation", fmt.Sprintf("have actions/attest name the image and %d files", len(p.files)), p.attested, p.lacksAttestation},
		{"the draft", fmt.Sprintf("make a draft of %s with %d files", p.version, len(p.files)), p.filled, p.fill},
		{"the tag of the image", "write " + p.registry.tag(p.version).String(), p.named, p.name},
		{"the release", "publish the draft", p.published, p.publish},
	}
}

// begin does what comes before the attestation, and says what has to be attested.
func (p *publication) begin(ctx context.Context, a asked) error {
	steps := p.steps()
	if err := p.survey(ctx, steps); err != nil {
		return err
	}
	for _, s := range steps[:2] {
		if err := p.take(ctx, s); err != nil {
			return err
		}
	}
	there, err := p.ask(ctx, steps[2])
	if err != nil {
		return err
	}
	if there {
		p.say("the attestation: it was there")
		return output(a.outputs, "subjects", "")
	}
	list, err := p.subjects(a.temporaries)
	if err != nil {
		return err
	}
	p.say("the attestation: actions/attest makes it now, from " + list)
	return output(a.outputs, "subjects", list)
}

// end does the rest. It takes nothing of the first call for granted: each of the six
// looks goes first here too.
func (p *publication) end(ctx context.Context) error {
	steps := p.steps()
	if err := p.survey(ctx, steps); err != nil {
		return err
	}
	for _, s := range steps {
		if err := p.take(ctx, s); err != nil {
			return err
		}
	}
	p.say(p.version + " is at " + p.page)
	return nil
}

// survey looks at every step before the first one writes, so what stops the last one
// is told while nothing is public yet, with all that is wrong at once.
func (p *publication) survey(ctx context.Context, steps []step) error {
	var wrong []error
	for _, s := range steps {
		if _, err := p.ask(ctx, s); err != nil {
			wrong = append(wrong, err)
		}
	}
	return errors.Join(wrong...)
}

// rehearse looks at each step, and says what a release would do.
func (p *publication) rehearse(ctx context.Context) error {
	var wrong []error
	for _, s := range p.steps() {
		done, err := p.ask(ctx, s)
		switch {
		case err != nil:
			wrong = append(wrong, err)
		case done:
			p.say(s.name + ": it is there")
		default:
			p.say(s.name + ": a release would " + s.will)
		}
	}
	return errors.Join(wrong...)
}

// output gives a value to the steps of the job that come after.
func output(file, name, value string) error {
	to, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(to, "%s=%s\n", name, value)
	return errors.Join(err, to.Close())
}
