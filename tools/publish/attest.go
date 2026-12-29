// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// provenance is what an attestation of this kind says: which run made these bytes.
const provenance = "https://slsa.dev/provenance/v1"

// statement is what an attestation signs, as actions/attest writes it.
type statement struct {
	PredicateType string
	Subject       []struct {
		Name   string
		Digest map[string]string
	}
	Predicate struct {
		BuildDefinition struct {
			ExternalParameters struct {
				Workflow struct{ Ref, Repository, Path string }
			}
			ResolvedDependencies []struct{ Digest map[string]string }
		}
	}
}

// attested says whether one attestation of this workflow, on this commit, names the
// image and each file. The digest of the image finds it, since a file may be the same in
// two releases. It reads what GitHub keeps for the repository and verifies no signature:
// that is for whoever installs, by `gh attestation verify`.
func (p *publication) attested(ctx context.Context) (bool, error) {
	var got struct {
		Attestations []struct {
			Bundle *struct {
				DSSEEnvelope struct{ Payload []byte }
			}
		}
	}
	err := p.github.call(ctx, http.MethodGet, fmt.Sprintf("/attestations/%s?per_page=%d", p.digest, page), nil, &got)
	if status(err) == http.StatusNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, one := range got.Attestations {
		if one.Bundle == nil {
			return false, errors.New("GitHub gives an attestation of the image and not what it says, so nobody can tell whether it is of this release. This program reads the form " + apiVersion + " of the API: move it to the one that GitHub has now")
		}
		var says statement
		if err := json.NewDecoder(bytes.NewReader(one.Bundle.DSSEEnvelope.Payload)).Decode(&says); err != nil {
			return false, fmt.Errorf("read an attestation of the image: %w", err)
		}
		if there, err := p.covers(says); there || err != nil {
			return there, err
		}
	}
	return false, nil
}

// covers says whether an attestation of this run names the image and each file. One with
// all of them and a name more says that the folder lost a file since then, which a
// release that is published can never get.
func (p *publication) covers(says statement) (bool, error) {
	build := says.Predicate.BuildDefinition
	from := build.ExternalParameters.Workflow
	if says.PredicateType != provenance || len(build.ResolvedDependencies) == 0 ||
		build.ResolvedDependencies[0].Digest["gitCommit"] != p.commit ||
		strings.TrimPrefix(from.Repository, "https://github.com/")+"/"+from.Path+"@"+from.Ref != p.workflow {
		return false, nil
	}
	names := map[string]string{}
	for _, one := range says.Subject {
		names[one.Name] = "sha256:" + one.Digest["sha256"]
	}
	for _, one := range p.attestable() {
		if names[one.name] != one.digest {
			return false, nil
		}
		delete(names, one.name)
	}
	for lost := range names {
		return false, fmt.Errorf("the attestation of this release names %s too, and the folder of the files has none. Start the job again with all of them", lost)
	}
	return true, nil
}

// attestable is the image, by its name in the registry, and then each file.
func (p *publication) attestable() []file {
	return append([]file{{name: p.registry.name.Name(), digest: p.digest}}, p.files...)
}

// subjects writes the list that actions/attest takes, in the form of shasum. One list
// makes one attestation, so all of it is there or none.
func (p *publication) subjects(folder string) (string, error) {
	var text strings.Builder
	for _, one := range p.attestable() {
		fmt.Fprintf(&text, "%s  %s\n", strings.TrimPrefix(one.digest, "sha256:"), one.name)
	}
	name := filepath.Join(folder, "subjects.txt")
	return name, os.WriteFile(name, []byte(text.String()), 0o600) //nolint:forbidigo // the action reads it once this program has ended
}

func (p *publication) lacksAttestation(context.Context) error {
	return late{errors.New("no attestation of this workflow names the image and every file. `publish image` and then actions/attest, with the list that it gives, come before this call")}
}
