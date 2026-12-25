// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
)

// daemon answers as Docker does to the few questions of a test, by the method
// and the path with no version, and keeps what it was sent.
type daemon struct {
	t       *testing.T
	answers map[string]string
	asked   []string
	sent    map[string][]byte
	// whole says that a container was removed with the volumes that are its
	// own.
	whole bool
}

func (d *daemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") {
		path = path[strings.IndexByte(path[1:], '/')+1:]
	}
	question := r.Method + " " + path
	d.whole = d.whole || r.Method == http.MethodDelete && r.URL.Query().Get("v") == "1"
	d.asked = append(d.asked, question)
	sent, err := io.ReadAll(r.Body)
	if err != nil {
		d.t.Error(err)
	}
	d.sent[question] = sent
	w.Header().Set("Api-Version", "1.52")
	w.Header().Set("Content-Type", "application/json")
	answer, ok := d.answers[question]
	if path == "/_ping" {
		return
	}
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		answer = `{"message":"it is not there"}`
	}
	if _, err := io.WriteString(w, answer); err != nil {
		d.t.Error(err)
	}
}

func docker(t *testing.T, answers map[string]string) (*Engine, *daemon) {
	t.Helper()
	d := &daemon{t: t, answers: answers, sent: make(map[string][]byte)}
	server := httptest.NewServer(d)
	t.Cleanup(server.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+server.Listener.Addr().String())
	e, err := New(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() }) // The server goes too.
	return e, d
}

func sent[T any](t *testing.T, d *daemon, question string) (form T) {
	t.Helper()
	if err := json.Unmarshal(d.sent[question], &form); err != nil {
		t.Fatalf("%s: %v", question, err)
	}
	return form
}

func TestAnEngineThatDoesNotAnswerIsKnownAtOnce(t *testing.T) {
	t.Setenv("DOCKER_HOST", "unix:///nowhere/docker.sock")
	if _, err := New(t.Context()); err == nil {
		t.Error("nobody is there, and it is taken for an engine")
	}
}

func TestTheClosedNetworkHangsFromNothing(t *testing.T) {
	e, d := docker(t, map[string]string{
		"POST /networks/create": `{"Id":"1"}`,
		"GET /networks/closed":  `{"Id":"1","Name":"closed","IPAM":{"Config":[{"Subnet":"fd00::/64"},{"Subnet":"10.1.0.0/24"}]}}`,
	})
	got, err := e.ClosedNetwork(t.Context(), "closed", map[string]string{"a": "b"})
	if err != nil || got != netip.MustParsePrefix("10.1.0.0/24") {
		t.Fatalf("%s, %v", got, err)
	}
	made := sent[network.CreateRequest](t, d, "POST /networks/create")
	if made.Driver != "macvlan" || !made.Internal || made.EnableIPv6 == nil || *made.EnableIPv6 || made.Labels["a"] != "b" {
		t.Errorf("%+v", made)
	}
	// With a parent it would hang from an interface of the machine.
	if len(made.Options) > 0 {
		t.Errorf("it has the options %v", made.Options)
	}
}

func TestTheUplinkIsMadeOnce(t *testing.T) {
	const there = `{"Id":"1","Name":"uplink","IPAM":{"Config":[{"Subnet":"10.2.0.0/24"}]}}`
	e, d := docker(t, map[string]string{"GET /networks/uplink": there})
	if got, err := e.Uplink(t.Context(), "uplink", nil); err != nil || got != netip.MustParsePrefix("10.2.0.0/24") {
		t.Errorf("%s, %v", got, err)
	}
	if slices.Contains(d.asked, "POST /networks/create") {
		t.Error("it was there, and was made again")
	}
	e, d = docker(t, map[string]string{"POST /networks/create": `{"Id":"1"}`})
	if got, err := e.Uplink(t.Context(), "uplink", nil); err == nil {
		t.Errorf("a network that is not there after it was made has the range %s", got)
	}
	if made := sent[network.CreateRequest](t, d, "POST /networks/create"); made.Driver != "bridge" ||
		made.Options["com.docker.network.bridge.enable_icc"] != "false" {
		t.Errorf("%+v", made)
	}
}

func TestAContainerHasTheRightsOfItsKind(t *testing.T) {
	type request struct {
		container.Config
		HostConfig container.HostConfig
	}
	for _, test := range []struct {
		name string
		spec Spec
		want func(request) bool
	}{
		{"a gateway", Spec{Capabilities: []string{"NET_ADMIN"}, ReadOnly: true, Memory: 1 << 20, Processes: 9}, func(r request) bool {
			return !r.HostConfig.Privileged && slices.Equal(r.HostConfig.CapDrop, []string{"ALL"}) &&
				slices.Equal(r.HostConfig.CapAdd, []string{"CAP_NET_ADMIN"}) &&
				slices.Contains(r.HostConfig.SecurityOpt, "no-new-privileges") && r.HostConfig.ReadonlyRootfs
		}},
		{"a capsule", Spec{AsRoot: true, Memory: 1 << 20, Processes: 9}, func(r request) bool {
			return r.HostConfig.Privileged && !r.HostConfig.ReadonlyRootfs
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			e, d := docker(t, map[string]string{"POST /containers/create": `{"Id":"made"}`})
			test.spec.Image, test.spec.Input, test.spec.Volumes = "an-image", true, map[string]string{"/cache": "lane"}
			if id, err := e.Create(t.Context(), test.spec); err != nil || id != "made" {
				t.Fatalf("%q, %v", id, err)
			}
			got := sent[request](t, d, "POST /containers/create")
			if !test.want(got) {
				t.Errorf("its rights are %+v", got.HostConfig)
			}
			// With no swap of its own it would have as much again.
			if got.HostConfig.Memory != 1<<20 || got.HostConfig.MemorySwap != 1<<20 || got.HostConfig.PidsLimit == nil || *got.HostConfig.PidsLimit != 9 {
				t.Errorf("its limits are %+v", got.HostConfig.Resources)
			}
			// One line of input and then its end: nobody adds to it.
			if got.Image != "an-image" || !got.OpenStdin || !got.StdinOnce || got.Tty || got.User != "0:0" {
				t.Errorf("its form is %+v", got.Config)
			}
			if len(got.HostConfig.Mounts) != 1 || got.HostConfig.Mounts[0].Source != "lane" || got.HostConfig.Mounts[0].Target != "/cache" {
				t.Errorf("its mounts are %+v", got.HostConfig.Mounts)
			}
		})
	}
}

func TestAContainerIsReadWithItsAddresses(t *testing.T) {
	e, _ := docker(t, map[string]string{"GET /containers/one/json": `{"Id":"1","Image":"sha256:2","Config":{"Labels":{"a":"b"}},
		"State":{"Running":false,"ExitCode":79},
		"NetworkSettings":{"Networks":{"closed":{"IPAddress":"10.1.0.2","IPPrefixLen":24},"left":{"IPAddress":""}}}}`})
	got, err := e.Container(t.Context(), "one")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "1" || got.Image != "sha256:2" || got.Labels["a"] != "b" || got.Running || got.Code != 79 {
		t.Errorf("%+v", got)
	}
	if len(got.Networks) != 1 || got.Networks["closed"] != netip.MustParsePrefix("10.1.0.2/24") {
		t.Errorf("its addresses are %v", got.Networks)
	}
	if _, err := e.Container(t.Context(), "other"); !Gone(err) {
		t.Errorf("one that is not there gives %v", err)
	}
}

func TestTheContainersGoBeforeWhatTheyHold(t *testing.T) {
	e, d := docker(t, map[string]string{
		"GET /containers/json":  `[{"Id":"c1"},{"Id":"gone"}]`,
		"GET /networks":         `[{"Id":"n1","Name":"closed"}]`,
		"GET /volumes":          `{"Volumes":[{"Name":"v1"}]}`,
		"DELETE /containers/c1": ``,
		"DELETE /networks/n1":   ``,
		"DELETE /volumes/v1":    ``,
	})
	if owned, err := e.Owned(t.Context(), "a=b"); err != nil || !slices.Equal(owned, []string{"container c1", "container gone", "network closed", "volume v1"}) {
		t.Errorf("%q, %v", owned, err)
	}
	// One of them went by itself, which is no failure.
	if err := e.Remove(t.Context(), "a=b"); err != nil {
		t.Error(err)
	}
	if !d.whole {
		t.Error("the volumes that were the container's alone stay")
	}
	var order []string
	for _, one := range d.asked {
		if name, ok := strings.CutPrefix(one, "DELETE /"); ok {
			order = append(order, name)
		}
	}
	if want := []string{"containers/c1", "containers/gone", "networks/n1", "volumes/v1"}; !slices.Equal(order, want) {
		t.Errorf("they went as %q", order)
	}
	if err := func() error { d.answers["GET /networks"] = `broken`; return e.Remove(t.Context(), "a=b") }(); err == nil {
		t.Error("the networks could not be read, and nothing says so")
	}
}

func TestEveryRangeOfTheEngineIsNamed(t *testing.T) {
	e, _ := docker(t, map[string]string{"GET /networks": `[
		{"Name":"bridge","IPAM":{"Config":[{"Subnet":"10.4.0.0/16"},{"Subnet":"fd00::/64"}]}},
		{"Name":"host","IPAM":{"Config":[]}},
		{"Name":"two","IPAM":{"Config":[{"Subnet":"10.5.0.0/16"},{"Subnet":"10.6.0.0/16"}]}}]`})
	got, err := e.Ranges(t.Context())
	want := []netip.Prefix{netip.MustParsePrefix("10.4.0.0/16"), netip.MustParsePrefix("10.5.0.0/16"), netip.MustParsePrefix("10.6.0.0/16")}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%v, %v", got, err)
	}
}
