// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// tagCommand makes the tag that a release waits for.
func (p *publication) tagCommand() string {
	return fmt.Sprintf("git tag -s %s %s -m 'Runpool %s' && git push origin %[1]s", p.version, p.commit, strings.TrimPrefix(p.version, "v"))
}

// tagged says whether the tag is there. It has to be an object of its own, whose
// signature GitHub verified and which names this version and the commit of the run.
func (p *publication) tagged(ctx context.Context) (bool, error) {
	var reference struct {
		Object struct{ Type, SHA string }
	}
	err := p.github.call(ctx, http.MethodGet, "/git/ref/tags/"+p.version, nil, &reference)
	if status(err) == http.StatusNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	const correct = "Make the tag again with %s, or take the next version when a tag may not be removed"
	at := reference.Object
	if at.Type != "tag" {
		return false, fmt.Errorf("the tag %s is not annotated: it is the %s %s, and nobody signed it. "+correct, p.version, at.Type, at.SHA, p.tagCommand())
	}
	var tag struct {
		Tag          string
		Object       struct{ Type, SHA string }
		Verification struct {
			Verified bool
			Reason   string
		}
	}
	if err := p.github.call(ctx, http.MethodGet, "/git/tags/"+at.SHA, nil, &tag); err != nil {
		return false, err
	}
	switch {
	case strings.HasPrefix(tag.Verification.Reason, "gpgverify_"): // its service did not answer, so this says nothing of the tag
		return false, late{fmt.Errorf("GitHub could not verify the signature of the tag %s: it says %q", p.version, tag.Verification.Reason)}
	case !tag.Verification.Verified:
		return false, fmt.Errorf("GitHub does not verify the signature of the tag %s: it says %q. "+correct, p.version, tag.Verification.Reason, p.tagCommand())
	case tag.Tag != p.version:
		return false, fmt.Errorf("the tag %s was signed as %s. "+correct, p.version, tag.Tag, p.tagCommand())
	case tag.Object.Type != "commit" || tag.Object.SHA != p.commit:
		return false, fmt.Errorf("the tag %s is on the %s %s, and this run is of the commit %s. Run the release of the commit that has the tag, or take the next version",
			p.version, tag.Object.Type, tag.Object.SHA, p.commit)
	}
	return true, nil
}

func (p *publication) lacksTag(context.Context) error {
	return errors.New("the tag " + p.version + " is not there. Make it with " + p.tagCommand() + ", and start the job again")
}
