// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"errors"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

const (
	made  = "2026-12-01T10:00:00.123456789Z"
	began = "2026-12-01T10:00:01Z"
	ended = "2026-12-01T10:05:00Z"
	never = "0001-01-01T00:00:00Z" // as Docker writes what did not happen
)

func at(t *testing.T, text string) time.Time {
	t.Helper()
	moment, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		t.Fatal(err)
	}
	return moment
}

func aContainer(id string, labels map[string]string) container.InspectResponse {
	return container.InspectResponse{
		ID: id, Name: "/the-" + id, Created: made, Config: &container.Config{Labels: labels},
		State: &container.State{Running: true, StartedAt: began, FinishedAt: never},
	}
}

// TestWhatAnInstanceHasIsListed, or what all have, with a part or none, or of it what a
// part or a runner has. What has no label of ours, or an empty one, is of no instance.
func TestWhatAnInstanceHasIsListed(t *testing.T) {
	capsule := engine.Owner{Instance: "mine", Part: engine.PartCapsule, Runner: "runner"}
	uplink, cache := engine.Owner{Instance: "mine", Part: engine.PartUplink}, engine.Owner{Instance: "mine", Part: engine.PartCache}
	other := engine.Owner{Instance: "other", Part: engine.PartCache}
	first := map[string]string{"io.runpool.managed": "true", "io.runpool.instance": "first", "io.runpool.role": "cache"}
	stranger := map[string]string{"maintainer": "somebody"}
	mine := []engine.Object{
		{Kind: engine.KindContainer, ID: "c", Name: "the-c", Owner: capsule, Labels: capsule.Labels(), Made: at(t, made),
			State: engine.State{Running: true, Started: at(t, began)}},
		{Kind: engine.KindNetwork, ID: "uplink-of-mine", Name: "runpool-mine-uplink", Owner: uplink, Labels: uplink.Labels(),
			Range: netip.MustParsePrefix("10.9.0.0/24"), Made: at(t, made)},
		{Kind: engine.KindVolume, ID: "lane", Name: "lane", Owner: cache, Labels: cache.Labels(), Made: at(t, began)},
	}
	ofOthers := []engine.Object{
		{Kind: engine.KindVolume, ID: "theirs", Name: "theirs", Owner: other, Labels: other.Labels()},
		{Kind: engine.KindVolume, ID: "old", Name: "old", Owner: engine.Owner{Instance: "first"}, Labels: first},
	}
	our := anUplink("mine")
	our.Created = at(t, made)
	s := &stock{t: t,
		containers: []container.InspectResponse{aContainer("c", capsule.Labels()), aContainer("s", stranger)},
		networks:   []network.Network{our, {ID: "bridge", Name: "bridge"}},
		volumes: []volume.Volume{
			{Name: "lane", Labels: cache.Labels(), CreatedAt: began}, {Name: "theirs", Labels: other.Labels()},
			{Name: "old", Labels: first}, {Name: "strange", Labels: stranger}, {Name: "nobody's", Labels: map[string]string{"io.runpool.instance": ""}},
		},
	}
	e := engineOf(t, s.answer)
	for of, want := range map[engine.Owner][]engine.Object{
		{Instance: "mine"}: mine, {Instance: engine.AnyInstance}: slices.Concat(mine, ofOthers), {Instance: "nobody"}: nil,
		{Instance: "mine", Runner: "runner"}: mine[:1], {Instance: "mine", Part: engine.PartUplink}: mine[1:2],
		{Instance: engine.AnyInstance, Part: engine.PartCache}: {mine[2], ofOthers[0]}, {Instance: "mine", Part: "another"}: nil, capsule: mine[:1],
	} {
		if got, err := e.Owned(t.Context(), of); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("of %+v it lists\n%+v, %v; want\n%+v", of, got, err, want)
		}
	}
	if got, err := e.Owned(t.Context(), engine.Owner{Runner: "runner"}); err == nil {
		t.Errorf("nobody said whose he asks, and was given %+v", got)
	}
}

// TestNothingElseIsAsked: a container of another runner that hangs, or a list of another
// kind, would take all the time of whoever asks.
func TestNothingElseIsAsked(t *testing.T) {
	ours, theirs := engine.Owner{Instance: "mine", Part: engine.PartGateway, Runner: "runner"}, engine.Owner{Instance: "mine", Part: engine.PartGateway, Runner: "another"}
	s := &stock{t: t, containers: []container.InspectResponse{aContainer("theirs", theirs.Labels()), aContainer("ours", ours.Labels())}}
	var asked []string
	e := engineOf(t, func(r *http.Request) (int, any, error) {
		_, what, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/") // after the version
		asked = append(asked, what)
		return s.answer(r)
	})
	if got, err := e.Owned(t.Context(), ours); err != nil || len(got) != 1 || got[0].ID != "ours" {
		t.Errorf("it lists %+v, %v", got, err)
	}
	if want := []string{"containers/json", "containers/ours/json"}; !slices.Equal(asked, want) {
		t.Errorf("it asked for %q; want %q", asked, want)
	}
}

// TestTheRangeOfANetworkIsFoundAgain by whoever did not make it, and is the one that who
// made it was given. A network that Docker is taking away has none left, and one with two is
// not as Runpool makes them: they are listed all the same, since somebody has to remove them.
func TestTheRangeOfANetworkIsFoundAgain(t *testing.T) {
	s, want := &stock{t: t, networks: []network.Network{anUplink("mine")}}, map[string]netip.Prefix{}
	partly := subnets("10.7.0.0/24") // Docker gives its containers addresses of one half
	partly[0].IPRange = netip.MustParsePrefix("10.7.0.128/25")
	for name, has := range map[string]struct {
		ranges []network.IPAMConfig
		told   netip.Prefix
	}{
		"none":                         {nil, netip.Prefix{}},
		"one of IPv6":                  {subnets("fd00::/64"), netip.Prefix{}},
		"every address":                {subnets("0.0.0.0/0"), netip.Prefix{}},
		"two":                          {subnets("10.8.0.0/24", "10.6.0.0/16"), netip.Prefix{}},
		"one by an address of its own": {subnets("10.5.0.9/24"), netip.MustParsePrefix("10.5.0.0/24")},
		"one of which a part is used":  {partly, netip.MustParsePrefix("10.7.0.0/24")},
	} {
		s.networks = append(s.networks, network.Network{ID: name, Labels: closedNetwork("mine").Labels, IPAM: network.IPAM{Config: has.ranges}})
		want[name] = has.told
	}
	first := engineOf(t, s.answer)
	out, err := first.Uplink(t.Context(), "mine")
	if err != nil {
		t.Fatal(err)
	}
	job, err := first.OpenJobNetwork(t.Context(), out, aGateway())
	if err != nil {
		t.Fatal(err)
	}
	want[out.ID], want[job.ID] = out.Range, job.Range
	all, err := engineOf(t, s.answer).Owned(t.Context(), engine.Owner{Instance: "mine"})
	got := map[string]netip.Prefix{}
	for _, one := range all {
		if one.Kind == engine.KindNetwork {
			got[one.ID] = one.Range
		}
	}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
}

// TestAContainerThatWentIsNotListed: it was there when Docker made its list.
func TestAContainerThatWentIsNotListed(t *testing.T) {
	ours := engine.Owner{Instance: "mine", Part: engine.PartProof}.Labels()
	s := &stock{t: t, containers: []container.InspectResponse{aContainer("goes", ours), aContainer("stays", ours)}}
	s.listed = func(kind string, _ *http.Request) {
		if kind == "containers" {
			s.containers = s.containers[1:]
		}
	}
	if got, err := engineOf(t, s.answer).Owned(t.Context(), engine.Owner{Instance: "mine"}); err != nil || len(got) != 1 || got[0].ID != "stays" {
		t.Errorf("got %+v, %v", got, err)
	}
}

// TestWhatCannotBeReadHidesNothingElse: whoever cleans goes on with the others, and
// is told of the one that he was not given. An engine that is lost is asked no more.
func TestWhatCannotBeReadHidesNothingElse(t *testing.T) {
	ours := engine.Owner{Instance: "mine", Part: engine.PartWork}.Labels()
	broken := aContainer("broken", ours)
	broken.Created = "today"
	for name, c := range map[string]struct {
		answer    error
		want, bad []string
	}{
		"each is asked":      {nil, []string{"first", "last", "n", "v"}, []string{"broken", "old"}},
		"the engine is lost": {io.ErrUnexpectedEOF, []string{"first"}, []string{"broken"}},
	} {
		s := &stock{t: t,
			containers: []container.InspectResponse{aContainer("first", ours), broken, aContainer("last", ours)},
			networks:   []network.Network{{ID: "n", Labels: ours}},
			volumes:    []volume.Volume{{Name: "old", Labels: ours, CreatedAt: "today"}, {Name: "v", Labels: ours}},
		}
		e := engineOf(t, func(r *http.Request) (int, any, error) {
			if c.answer != nil && strings.HasSuffix(r.URL.Path, "/broken/json") {
				return 0, nil, c.answer
			}
			return s.answer(r)
		})
		all, err := e.Owned(t.Context(), engine.Owner{Instance: "mine"})
		var got []string
		for _, one := range all {
			got = append(got, one.ID)
		}
		if !slices.Equal(got, c.want) || err == nil || slices.ContainsFunc(c.bad, func(one string) bool { return !strings.Contains(err.Error(), one) }) {
			t.Errorf("%s: it lists %q, and says %v; want %q, and a word of %q", name, got, err, c.want, c.bad)
		}
	}
}

// TestAListThatIsNotWholeIsAnError: what is not in it would never be removed. The others
// are given all the same.
func TestAListThatIsNotWholeIsAnError(t *testing.T) {
	for _, kind := range []string{"containers/json", "networks", "volumes", "containers/c/json"} {
		s, all := everyKind(t, engine.Owner{Instance: "mine"})
		e := engineOf(t, func(r *http.Request) (int, any, error) {
			if strings.HasSuffix(r.URL.Path, "/"+kind) {
				return said(http.StatusInternalServerError, "it says no")
			}
			return s.answer(r)
		})
		if got, err := e.Owned(t.Context(), engine.Owner{Instance: "mine"}); err == nil || len(got) != len(all)-1 {
			t.Errorf("with no answer about %s it lists %+v, %v", kind, got, err)
		}
	}
}

// TestWhatCannotBeReadIsAnError, and not a thing with no time or no state: whoever
// looks for what is old, or for what runs, would judge it wrongly.
func TestWhatCannotBeReadIsAnError(t *testing.T) {
	ours := engine.Owner{Instance: "mine", Part: engine.PartWork}.Labels()
	noTime, noState := aContainer("c", ours), aContainer("c", ours)
	noTime.Created, noState.State = "today", nil
	for name, s := range map[string]*stock{
		"a container made at no time": {containers: []container.InspectResponse{noTime}},
		"a container with no state":   {containers: []container.InspectResponse{noState}},
		"a volume made at no time":    {volumes: []volume.Volume{{Name: "v", Labels: ours, CreatedAt: "today"}}},
	} {
		s.t = t
		if got, err := engineOf(t, s.answer).Owned(t.Context(), engine.Owner{Instance: "mine"}); err == nil {
			t.Errorf("%s was listed as %+v", name, got)
		}
	}
}

// TestAStateIsReadWhole. One that never started has no time, and no other thing
// than that tells it from one that ended well.
func TestAStateIsReadWhole(t *testing.T) {
	for name, c := range map[string]struct {
		found *container.State
		want  engine.State
		wrong bool
	}{
		"it never started": {&container.State{StartedAt: never, FinishedAt: never}, engine.State{}, false},
		"it has no times":  {&container.State{}, engine.State{}, false},
		"it runs":          {&container.State{Running: true, StartedAt: began, FinishedAt: never}, engine.State{Running: true, Started: at(t, began)}, false},
		"it had no memory left": {&container.State{ExitCode: 137, OOMKilled: true, StartedAt: began, FinishedAt: ended},
			engine.State{Code: 137, OutOfMemory: true, Started: at(t, began), Ended: at(t, ended)}, false},
		"its start is no time": {&container.State{StartedAt: "today"}, engine.State{}, true},
		"its end is no time":   {&container.State{StartedAt: began, FinishedAt: "today"}, engine.State{}, true},
		"it has none":          {nil, engine.State{}, true},
	} {
		if got, err := stateOf(c.found); (err != nil) != c.wrong || !c.wrong && got != c.want {
			t.Errorf("%s: got %+v, %v; want %+v, and an error: %v", name, got, err, c.want, c.wrong)
		}
	}
}

// everyKind has one thing of each kind of the same owner.
func everyKind(t *testing.T, o engine.Owner) (s *stock, all []engine.Object) {
	t.Helper()
	s = &stock{t: t,
		containers: []container.InspectResponse{aContainer("c", o.Labels())},
		networks:   []network.Network{{ID: "n", Labels: o.Labels()}},
		volumes:    []volume.Volume{{Name: "v", Labels: o.Labels()}},
	}
	for kind, id := range map[engine.ObjectKind]string{engine.KindContainer: "c", engine.KindNetwork: "n", engine.KindVolume: "v"} {
		all = append(all, engine.Object{Kind: kind, ID: id, Owner: o})
	}
	return s, all
}

// TestWhatIsOursGoes, a container also while it runs and with its unnamed volumes.
// The second time there is nothing to do.
func TestWhatIsOursGoes(t *testing.T) {
	s, all := everyKind(t, engine.Owner{Instance: "mine", Part: engine.PartWork, Runner: "runner"})
	e := engineOf(t, s.answer)
	for range 2 {
		for _, one := range all {
			if err := e.Remove(t.Context(), one); err != nil {
				t.Errorf("the %s: %v", one.Kind, err)
			}
		}
	}
	slices.Sort(s.changes)
	if want := []string{"DELETE containers/c?force=1&v=1", "DELETE networks/n", "DELETE volumes/v"}; !slices.Equal(s.changes, want) {
		t.Errorf("it asked for %q; want %q", s.changes, want)
	}
}

// TestAnotherOwnersThingStays. The labels are read again, since a volume may have
// gone and come back with the same name.
func TestAnotherOwnersThingStays(t *testing.T) {
	ours := engine.Owner{Instance: "mine", Part: engine.PartWork, Runner: "runner"}
	for name, owner := range map[string]engine.Owner{
		"of another runner":   {Instance: "mine", Part: engine.PartWork, Runner: "another"},
		"of another part":     {Instance: "mine", Part: engine.PartCache, Runner: "runner"},
		"of another instance": {Instance: "other", Part: engine.PartWork, Runner: "runner"},
		"of nobody":           {},
	} {
		s, all := everyKind(t, owner)
		e := engineOf(t, s.answer)
		for _, one := range all {
			one.Owner = ours
			if err := e.Remove(t.Context(), one); !errors.Is(err, engine.ErrForeignResource) {
				t.Errorf("the %s %s gave %v", one.Kind, name, err)
			}
		}
		if len(s.changes) > 0 {
			t.Errorf("%s: it asked for %q", name, s.changes)
		}
	}
}

// TestWhatHasNoPartIsNotRemoved, also when whoever asks says it as he read it.
func TestWhatHasNoPartIsNotRemoved(t *testing.T) {
	s, all := everyKind(t, engine.Owner{Instance: "first"})
	for _, one := range all {
		if err := engineOf(t, s.answer).Remove(t.Context(), one); !errors.Is(err, engine.ErrForeignResource) {
			t.Errorf("the %s gave %v", one.Kind, err)
		}
	}
	if len(s.changes) > 0 {
		t.Errorf("it asked for %q", s.changes)
	}
}

// TestWhatIsInUseStays, and that is no name that is taken. One that goes between
// the look and the removal is gone, as was asked.
func TestWhatIsInUseStays(t *testing.T) {
	for status, wrong := range map[int]bool{http.StatusConflict: true, http.StatusForbidden: true, http.StatusNotFound: false} {
		s, all := everyKind(t, engine.Owner{Instance: "mine", Part: engine.PartWork})
		s.refuses = func(r *http.Request) int {
			if r.Method == http.MethodDelete {
				return status
			}
			return 0
		}
		for _, one := range all {
			if err := engineOf(t, s.answer).Remove(t.Context(), one); (err != nil) != wrong || errors.Is(err, engine.ErrAlreadyExists) {
				t.Errorf("the %s that Docker answers with %d gave %v", one.Kind, status, err)
			}
		}
	}
}

// TestAVolumeIsOfWhoMadeIt: whoever asks for one that is there is given it only if
// it is his.
func TestAVolumeIsOfWhoMadeIt(t *testing.T) {
	ours, theirs := engine.Owner{Instance: "mine", Part: engine.PartCache}, engine.Owner{Instance: "other", Part: engine.PartCache}
	s := &stock{t: t, volumes: []volume.Volume{{Name: "taken", Labels: theirs.Labels()}, {Name: "strange"}}}
	e := engineOf(t, s.answer)
	for range 2 {
		if err := e.MakeVolume(t.Context(), "lane", ours); err != nil {
			t.Error(err)
		}
	}
	if len(s.volumes) != 3 || !reflect.DeepEqual(s.volumes[2].Labels, ours.Labels()) {
		t.Errorf("the volumes are %+v", s.volumes)
	}
	for _, name := range []string{"taken", "strange"} {
		if err := e.MakeVolume(t.Context(), name, ours); !errors.Is(err, engine.ErrForeignResource) {
			t.Errorf("the volume %q gave %v", name, err)
		}
	}
	asked := len(s.changes)
	for name, o := range map[string]engine.Owner{
		"": ours, "of no part": {Instance: "mine"}, "of a part of networks": {Instance: "mine", Part: engine.PartUplink},
		"of no instance": {Part: engine.PartCache}, "of every instance": {Instance: engine.AnyInstance, Part: engine.PartCache},
	} {
		if err := e.MakeVolume(t.Context(), name, o); err == nil || len(s.changes) != asked {
			t.Errorf("the volume %q for %+v gave %v, after %q", name, o, err, s.changes[asked:])
		}
	}
}

// TestAVolumeThatNobodySawIsAnError: Docker did not make it, or does not say whose
// it is.
func TestAVolumeThatNobodySawIsAnError(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodGet} {
		o := engine.Owner{Instance: "mine", Part: engine.PartCache}
		s := &stock{t: t, volumes: []volume.Volume{{Name: "lane", Labels: o.Labels()}}}
		s.refuses = func(r *http.Request) int {
			if r.Method == method {
				return http.StatusInternalServerError
			}
			return 0
		}
		if err := engineOf(t, s.answer).MakeVolume(t.Context(), "lane", o); err == nil {
			t.Errorf("when Docker refuses %s, nobody is told", method)
		}
	}
}
