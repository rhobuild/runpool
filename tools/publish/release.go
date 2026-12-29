// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
)

// author is whose the releases are that a job makes with its own token.
const author = "github-actions[bot]"

// release is one of GitHub, a draft or not.
type release struct {
	ID     int64
	Tag    string `json:"tag_name"`
	Draft  bool
	Page   string `json:"html_url"`
	Author struct{ Login string }
}

// asset is a file that a release has.
type asset struct {
	ID          int64
	Name, State string
	Digest      string
}

// words are what this program writes in a release.
type words struct {
	Tag        string `json:"tag_name"`
	Name       string `json:"name"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Latest     string `json:"make_latest,omitempty"`
}

// words name no commit. The tag is there, so GitHub does not use one, and it refuses the
// token of a job when the workflows of that commit are not those of main now.
func (p *publication) words(draft bool) words {
	w := words{Tag: p.version, Name: p.version, Body: p.text, Draft: draft, Prerelease: strings.Contains(p.version, "-")}
	switch {
	case draft: // it is nowhere the latest one
	case w.Prerelease:
		w.Latest = "false"
	default:
		w.Latest = "legacy" // by its version, so that a correction of an older one does not take the place
	}
	return w
}

// releases gives the published one of this version, or nil, and its drafts that a job
// made, the oldest first. The draft of a person is his, and nothing here touches it.
func (p *publication) releases(ctx context.Context) (published *release, drafts []release, err error) {
	all, err := list[release](ctx, p.github, "/releases")
	if err != nil {
		return nil, nil, err
	}
	for _, one := range all {
		switch {
		case one.Tag != p.version:
		case !one.Draft:
			published = &one
		case one.Author.Login == author:
			drafts = append(drafts, one)
		}
	}
	slices.SortFunc(drafts, func(a, b release) int { return cmp.Compare(a.ID, b.ID) })
	return published, drafts, nil
}

// compare gives the files that a release lacks, and what a cut upload left in it. In a
// published one that stays, and it is no file that anybody can take.
func (p *publication) compare(ctx context.Context, one release) (lacks []file, cut []asset, err error) {
	there, err := list[asset](ctx, p.github, fmt.Sprintf("/releases/%d/assets", one.ID))
	if err != nil {
		return nil, nil, err
	}
	what, correct := "the draft of "+p.version, "Delete that draft, at "+one.Page+", and start the job again"
	if !one.Draft {
		what, correct = "the release "+p.version, "It is published and does not change: take the next version"
	}
	lacks = slices.Clone(p.files)
	for _, a := range there {
		at := slices.IndexFunc(lacks, func(f file) bool { return f.name == a.Name })
		switch {
		case a.State != "uploaded" || a.Digest == "":
			cut = append(cut, a)
		case at < 0:
			return nil, nil, fmt.Errorf("%s has the file %s, which is not of this release. %s", what, a.Name, correct)
		case a.Digest != lacks[at].digest:
			return nil, nil, fmt.Errorf("%s has %s as %s, and here it is %s. %s", what, a.Name, a.Digest, lacks[at].digest, correct)
		default:
			lacks = slices.Delete(lacks, at, at+1)
		}
	}
	switch {
	case one.Draft:
		return lacks, cut, nil
	case len(lacks) > 0:
		return nil, nil, fmt.Errorf("%s has no whole %s. %s", what, lacks[0].name, correct)
	}
	return nil, nil, nil
}

// filled says whether one draft has every file, or the release that came of it.
func (p *publication) filled(ctx context.Context) (bool, error) {
	published, drafts, err := p.releases(ctx)
	if err != nil {
		return false, err
	}
	if published != nil {
		drafts = []release{*published}
	}
	if len(drafts) == 0 {
		return false, nil
	}
	lacks, cut, err := p.compare(ctx, drafts[0])
	return len(drafts) == 1 && len(lacks) == 0 && len(cut) == 0, err
}

// fill makes the draft, or goes on with the oldest one. GitHub takes two drafts of one
// tag, so there may be a second when it did not show the first in time: it is removed.
func (p *publication) fill(ctx context.Context) error {
	_, drafts, err := p.releases(ctx)
	if err != nil {
		return err
	}
	if len(drafts) == 0 {
		var made release
		if err := p.github.call(ctx, http.MethodPost, "/releases", p.words(true), &made); err != nil {
			return err
		}
		drafts = []release{made}
	}
	for _, spare := range drafts[1:] {
		if err := p.remove(ctx, fmt.Sprintf("/releases/%d", spare.ID)); err != nil {
			return err
		}
	}
	lacks, cut, err := p.compare(ctx, drafts[0])
	if err != nil {
		return err
	}
	for _, one := range cut {
		if err := p.remove(ctx, fmt.Sprintf("/releases/assets/%d", one.ID)); err != nil {
			return err
		}
	}
	for _, one := range lacks {
		if err := p.upload(ctx, drafts[0], one); err != nil {
			return err
		}
	}
	return nil
}

// remove takes away what is there. What is gone already is removed.
func (p *publication) remove(ctx context.Context, path string) error {
	if err := p.github.call(ctx, http.MethodDelete, path, nil, nil); status(err) != http.StatusNotFound {
		return err
	}
	return nil
}

// upload gives a file to a release. GitHub refuses a second one of the same name.
func (p *publication) upload(ctx context.Context, to release, one file) error {
	from, err := os.Open(one.path)
	if err != nil {
		return err
	}
	defer func() { _ = from.Close() }() // it was only read
	ctx, cancel := context.WithTimeout(ctx, uploadLimit)
	defer cancel()
	address := fmt.Sprintf("%s/repos/%s/releases/%d/assets?name=%s", uploads, p.github.repository, to.ID, url.QueryEscape(one.name))
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, from)
	if err != nil {
		return err
	}
	request.ContentLength = one.size
	request.Header.Set("Content-Type", "application/octet-stream")
	return p.github.send(request, nil)
}

func (p *publication) published(ctx context.Context) (bool, error) {
	one, _, err := p.releases(ctx)
	if one != nil {
		p.page = one.Page
	}
	return one != nil, err
}

// publish is what nobody can take back: from then on GitHub changes neither the tag nor
// a file. So it looks once more at both. With no tag there GitHub would make one, on the
// newest commit of main.
func (p *publication) publish(ctx context.Context) error {
	if there, err := p.tagged(ctx); err != nil || !there {
		return cmp.Or(err, p.lacksTag(ctx))
	}
	if whole, err := p.filled(ctx); err != nil || !whole {
		return cmp.Or(err, error(late{errors.New("the draft is no longer whole")}))
	}
	_, drafts, err := p.releases(ctx)
	if err != nil || len(drafts) != 1 {
		return cmp.Or(err, error(late{fmt.Errorf("there are %d drafts, and there was one", len(drafts))}))
	}
	return p.github.call(ctx, http.MethodPatch, fmt.Sprintf("/releases/%d", drafts[0].ID), p.words(false), nil)
}
