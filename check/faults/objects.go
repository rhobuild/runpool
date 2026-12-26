// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	adapterNetworks = "internal/engine/docker/networks.go"
	adapterOwned    = "internal/engine/docker/owned.go"
	adapterRemove   = "internal/engine/docker/remove.go"
	adapterUplink   = "internal/engine/docker/uplink.go"

	uplinkApart  = "TestTheUplinkIsOursAndKeepsItsGatewaysApart"
	uplinkJudged = "TestAnUplinkWithOtherOptionsIsAnError/"
	endOfNews    = "TestTheEndOfTheNewsIsTold/"
)

func init() { List = append(List, objects...) }

// objects is what would let Docker give a network or a volume of another for ours,
// take away what is not ours, or leave behind what is.
var objects = []Fault{
	{
		Name: "the gateways of an uplink reach each other",
		File: adapterUplink,
		Old:  `map[string]string{apart: "false"}`,
		New:  "map[string]string{}",
		Test: uplinkApart,
	},
	{
		Name: "an uplink is made with IPv6 where the daemon says so",
		File: adapterUplink,
		Old:  "EnableIPv6: &no,",
		New:  "EnableIPv6: map[bool]*bool{true: &no}[false],",
		Test: uplinkApart,
	},
	{
		Name: "an uplink whose gateways reach each other is taken as it is",
		File: adapterUplink,
		Old:  `one.Options[apart] != "false"`,
		New:  `one.Options[apart] == "false" && one.Name == ""`,
		Test: uplinkJudged + `enable_icc="true"`,
	},
	{
		Name: "an uplink that nothing leaves by is taken as it is",
		File: adapterUplink,
		Old:  "	case one.Internal:",
		New:  "	case one.Internal && one.EnableIPv6:",
		Test: uplinkJudged + "internal",
	},
	{
		Name: "of two uplinks the first is taken",
		File: adapterUplink,
		Old:  "	case 1:",
		New:  "	case 1, 2:",
		Test: uplinkJudged + "and_\"a_second\"",
	},
	{
		Name: "an uplink with no range is told as one with IPv6",
		File: adapterUplink,
		Old:  `return "has no IPv4 range"`,
		New:  `return "has IPv6"`,
		Test: uplinkJudged + "no_IPv4_range",
	},
	{
		Name: "whoever asks for the uplink of all is given somebody's",
		File: adapterUplink,
		Old:  "!engine.OneInstance(instance)",
		New:  `instance == ""`,
		Test: "TestAnUplinkOfNobodyIsAnError",
	},
	{
		Name: "whoever comes second for an uplink is given an error",
		File: adapterUplink,
		Old:  "refused != nil && !cerrdefs.IsConflict(refused)",
		New:  "refused != nil && (true || cerrdefs.IsConflict(refused))",
		Test: "TestTwoWhoAskAtOnceHaveOneUplink",
	},
	{
		Name: "a name that another network has is told as nothing there",
		File: adapterUplink,
		Old:  "refused != nil && errors.Is(err, engine.ErrNotFound)",
		New:  "refused != nil && err == nil",
		Test: "TestANameProvesNoOwner",
	},
	{
		Name: "a network that takes its addresses from elsewhere has every range",
		File: adapterNetworks,
		Old:  "config.Subnet.Bits() > 0",
		New:  "config.Subnet.Bits() >= 0",
		Test: "TestTheRangesAreOfEveryNetwork",
	},
	{
		Name: "an engine that stops ends its news as if there were no more",
		File: adapterNetworks,
		Old:  "			if errors.Is(err, io.EOF) {",
		New:  "			if errors.Is(err, io.EOF) {\n				return nil",
		Test: endOfNews + "Docker_stops_in_good_order",
	},
	{
		Name: "a network that goes is not told",
		File: adapterNetworks,
		Old:  "string(events.ActionCreate), string(events.ActionDestroy),",
		New:  "string(events.ActionCreate),",
		Test: endOfNews + "whoever_listens_has_enough",
	},
	{
		Name: "nobody said whose he asks, and is given what all have",
		File: adapterOwned,
		Old:  `	if instance == "" {`,
		New:  `	if instance == engine.AnyInstance+engine.AnyInstance {`,
		Test: "TestWhatAnInstanceHasIsListed",
	},
	{
		Name: "a container that goes away leaves nobody the list of the others",
		File: adapterOwned,
		Old:  "errors.Is(err, engine.ErrNotFound): // it went after the list was made",
		New:  "false:",
		Test: "TestAContainerThatWentIsNotListed",
	},
	{
		Name: "a container that cannot be read hides the others",
		File: adapterOwned,
		Old:  "ctx.Err() != nil, errors.Is(err, engine.ErrUnavailable): // as the next ones would",
		New:  "true:",
		Test: "TestWhatCannotBeReadHidesNothingElse",
	},
	{
		Name: "a container that cannot be read is not told",
		File: adapterOwned,
		Old:  "			unread = errors.Join(unread, err)",
		New:  "",
		Test: "TestAListThatIsNotWholeIsAnError",
	},
	{
		Name: "a container that does not run is not listed",
		File: adapterOwned,
		Old:  "client.ContainerListOptions{All: true, Filters: ours}",
		New:  "client.ContainerListOptions{Filters: ours}",
		Test: "TestWhatAnInstanceHasIsListed",
	},
	{
		Name: "a container that had no memory left is said to have ended by itself",
		File: adapterOwned,
		Old:  "OutOfMemory: found.OOMKilled,",
		New:  "OutOfMemory: false,",
		Test: "TestAStateIsReadWhole",
	},
	{
		Name: "what another owner has is removed, since its name was ours",
		File: adapterRemove,
		Old:  "err == nil && found.Owner != o.Owner",
		New:  "err == nil && found.Owner != o.Owner && false",
		Test: "TestAnotherOwnersThingStays",
	},
	{
		Name: "what version 1 made is removed",
		File: adapterRemove,
		Old:  `	if o.Owner.Part == "" {`,
		New:  `	if o.Owner == (engine.Owner{}) {`,
		Test: "TestWhatHasNoPartIsNotRemoved",
	},
	{
		Name: "a container that goes leaves its unnamed volumes",
		File: adapterRemove,
		Old:  "Force: true, RemoveVolumes: true",
		New:  "Force: true",
		Test: "TestWhatIsOursGoes",
	},
	{
		Name: "what is in use is told as a name that is taken",
		File: adapterRemove,
		Old:  "ofObject(ctx, e.remove(ctx, found))",
		New:  "ofDocker(ctx, e.remove(ctx, found))",
		Test: "TestWhatIsInUseStays",
	},
	{
		Name: "a volume of another serves as ours",
		File: adapterRemove,
		Old:  "err == nil && made.Owner != o",
		New:  "err == nil && made.Owner != o && false",
		Test: "TestAVolumeIsOfWhoMadeIt",
	},
	{
		Name: "a volume is marked as of every instance",
		File: adapterRemove,
		Old:  "!engine.OneInstance(o.Instance)",
		New:  `o.Instance == ""`,
		Test: "TestAVolumeIsOfWhoMadeIt",
	},
}
