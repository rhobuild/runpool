// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/engine"
)

// daemon answers the requests of a client with no network between the two. A body
// that is a reader goes as it is, and any other one as JSON.
type daemon func(*http.Request) (status int, body any, err error)

func (d daemon) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body, err := d(r)
	if err != nil {
		return nil, err
	}
	content, ok := body.(io.Reader)
	if !ok {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		content = bytes.NewReader(encoded)
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(content),
		Request:    r,
	}, nil
}

func clientOf(t *testing.T, d daemon) *Client {
	t.Helper()
	return &Client{cli: speaking(t, d, "1.50"), onCleanupError: func(string, error) {}}
}

func speaking(t *testing.T, d daemon, version string) *client.Client {
	t.Helper()
	cli, err := client.New(client.WithHTTPClient(&http.Client{Transport: d}), client.WithAPIVersion(version))
	if err != nil {
		t.Fatal(err)
	}
	return cli
}

// object is what the daemon holds, of any kind.
type object struct {
	id     string
	labels map[string]string
}

func ownedBy(id string, instance assignment.InstanceID, lease assignment.LeaseID) object {
	return object{id, engine.Ownership{Instance: instance, Lease: lease, Kind: engine.KindVolume, Role: engine.RoleDindData}.Labels()}
}

// answer gives the object in the form of each kind.
func (o object) answer(kind string) map[string]any {
	switch kind {
	case "containers":
		return map[string]any{"Id": o.id, "Config": map[string]any{"Labels": o.labels}, "Labels": o.labels}
	case "networks":
		return map[string]any{"Id": o.id, "Labels": o.labels}
	}
	return map[string]any{"Name": o.id, "Labels": o.labels}
}

// kindOf reads which kind a request is about, from a path such as
// /v1.50/containers/json.
func kindOf(r *http.Request) string {
	return strings.Split(strings.Trim(r.URL.Path, "/"), "/")[1]
}

// TestOnlyTheObjectOfItsLeaseIsRemoved: a name is used again, so what is behind
// it may be of another job that still runs, or of nobody that this program
// knows. The labels decide, and nothing is removed on a doubt.
func TestOnlyTheObjectOfItsLeaseIsRemoved(t *testing.T) {
	for name, found := range map[string]object{
		"of this lease":        ownedBy("x", "mine", "lease"),
		"of it, and in use":    ownedBy("x", "mine", "lease"),
		"of another lease":     ownedBy("x", "mine", "other"),
		"of another instance":  ownedBy("x", "other", "lease"),
		"of nobody it can say": {id: "x"},
	} {
		t.Run(name, func(t *testing.T) {
			var removed []string
			c := clientOf(t, func(r *http.Request) (int, any, error) {
				if r.Method == http.MethodDelete {
					removed = append(removed, kindOf(r))
					if name == "of it, and in use" {
						return said(http.StatusConflict, "it is in use")
					}
					return http.StatusNoContent, nil, nil
				}
				return http.StatusOK, found.answer(kindOf(r)), nil
			})
			var want []string
			for kind, remove := range map[string]func(context.Context, string, assignment.InstanceID, assignment.LeaseID) error{
				"containers": c.RemoveOwnedContainer, "networks": c.RemoveOwnedNetwork, "volumes": c.RemoveOwnedVolume,
			} {
				err := remove(t.Context(), "x", "mine", "lease")
				switch name {
				case "of this lease":
					want = append(want, kind)
					if err != nil {
						t.Errorf("%s: %v", kind, err)
					}
				case "of it, and in use":
					want = append(want, kind)
					if err == nil {
						t.Errorf("%s: nobody hears that it stays", kind)
					}
				default:
					if !errors.Is(err, engine.ErrForeignResource) {
						t.Errorf("%s: got %v; want it refused as foreign", kind, err)
					}
				}
			}
			if !slices.Equal(removed, want) {
				t.Errorf("removed %v; want %v", removed, want)
			}
		})
	}
}

// TestAnInstanceListsWhatIsItsOwn, on a daemon that holds what other programs
// and other instances made. What it lists is what a sweep may remove.
func TestAnInstanceListsWhatIsItsOwn(t *testing.T) {
	held := []object{ownedBy("mine", "mine", "lease"), ownedBy("theirs", "other", "lease"), {id: "stranger"}}
	c := clientOf(t, func(r *http.Request) (int, any, error) {
		var filters struct{ Label map[string]bool }
		if err := json.Unmarshal([]byte(r.URL.Query().Get("filters")), &filters); err != nil {
			return 0, nil, err
		}
		found := []map[string]any{}
		for _, one := range held {
			if !slices.ContainsFunc(keys(filters.Label), func(label string) bool {
				key, value, _ := strings.Cut(label, "=")
				return one.labels[key] != value
			}) {
				found = append(found, one.answer(kindOf(r)))
			}
		}
		if kindOf(r) == "volumes" {
			return http.StatusOK, map[string]any{"Volumes": found}, nil
		}
		return http.StatusOK, found, nil
	})
	got := map[string][]string{}
	containers, err := c.ListOwnedContainers(t.Context(), "mine")
	for _, one := range containers {
		got["containers"] = append(got["containers"], one.ID)
	}
	networks, networksErr := c.ListOwnedNetworks(t.Context(), "mine")
	for _, one := range networks {
		got["networks"] = append(got["networks"], one.ID)
	}
	volumes, volumesErr := c.ListOwnedVolumes(t.Context(), "mine")
	for _, one := range volumes {
		got["volumes"] = append(got["volumes"], one.ID)
	}
	if err := errors.Join(err, networksErr, volumesErr); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"containers", "networks", "volumes"} {
		if !slices.Equal(got[kind], []string{"mine"}) {
			t.Errorf("%s: it lists %v; want its own alone", kind, got[kind])
		}
	}
}

func keys(set map[string]bool) (all []string) {
	for key := range set {
		all = append(all, key)
	}
	return all
}

// TestAVolumeOfAnotherOwnerIsNotUsed: its name is the one that this instance
// would give, and what is in it is not what this instance put there.
func TestAVolumeOfAnotherOwnerIsNotUsed(t *testing.T) {
	c := clientOf(t, func(r *http.Request) (int, any, error) {
		return http.StatusOK, ownedBy(path.Base(r.URL.Path), "other", "").answer("volumes"), nil
	})
	for instance, want := range map[assignment.InstanceID]error{"other": nil, "mine": engine.ErrForeignResource} {
		if err := c.EnsureOwnedVolume(t.Context(), "lane", ownedBy("", instance, "").labels); !errors.Is(err, want) {
			t.Errorf("the volume of other is asked for by %s: got %v; want %v", instance, err, want)
		}
	}
}

// TestAnIsolatedNetworkGivesTheMachineNoAddress, by IPv6 either: a machine that has none
// shows no difference.
func TestAnIsolatedNetworkGivesTheMachineNoAddress(t *testing.T) {
	var asked network.CreateRequest
	c := clientOf(t, func(r *http.Request) (int, any, error) {
		return http.StatusCreated, network.CreateResponse{ID: "n"}, json.NewDecoder(r.Body).Decode(&asked)
	})
	_, err := c.CreateNetwork(t.Context(), engine.NetworkSpec{Name: "of a job", Isolated: true})
	if key := "com.docker.network.bridge.gateway_mode_ipv"; err != nil || asked.Options[key+"4"] != "isolated" || asked.Options[key+"6"] != "isolated" {
		t.Errorf("it is asked for with %v, %v", asked.Options, err)
	}
}
