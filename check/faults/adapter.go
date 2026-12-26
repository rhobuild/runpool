// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	adapterEngine = "internal/engine/docker/engine.go"
	adapterErrors = "internal/engine/docker/errors.go"
	adapterFacts  = "internal/engine/docker/daemon.go"
	adapterFloor  = "internal/engine/docker/floor.go"
	adapterImages = "internal/engine/docker/images.go"
	adapterPull   = "internal/engine/docker/pull.go"
	adapterSelf   = "internal/engine/docker/self.go"

	errorMeans   = "TestAnErrorKeepsItsMeaning/"
	digestOf     = "TestTheDigestIsOfTheNameThatWasAsked/"
	triedAgain   = "TestAPullIsTriedAgainForWhatPasses/"
	floorTold    = "TestTheFloorIsToldAndNotImposed/"
	ownContainer = "TestOurOwnContainerIsFoundOrSaidWhy/"
)

func init() { List = append(List, adapter...) }

// adapter is what would let Docker give a fact, an image or a container for
// another one, or take a login to where it is not of.
var adapter = []Fault{
	{
		Name: "a login goes to another registry than its own",
		File: adapterImages,
		Old:  "login.Registry != of",
		New:  "false",
		Test: "TestACredentialGoesToItsRegistryAlone/of_another_registry",
	},
	{
		Name: "a machine takes an image that it cannot run",
		File: adapterImages,
		Old:  "	if brought.Architecture != architecture {",
		New:  "	if false {",
		Test: "TestAnImageOfAnotherMachineIsRefused",
	},
	{
		Name: "a tag is pulled as if it always had the same bytes",
		File: adapterImages,
		Old:  `return engine.Image{}, fmt.Errorf("pull %q: a tag may have other bytes tomorrow, and only a digest serves", name)`,
		New:  "return e.Image(ctx, name)",
		Test: "TestAPullIsOfOneImage",
	},
	{
		Name: "an image has the digest that another registry gives it",
		File: adapterImages,
		Old:  "		if of == repository {",
		New:  `		if of != "" || of == repository {`,
		Test: digestOf + "by_its_tag",
	},
	{
		Name: "an image that was loaded is said to come from a registry",
		File: adapterImages,
		Old:  "found.Identity == nil || len(found.Identity.Pull) == 0",
		New:  "false",
		Test: digestOf + "loaded_in_containerd",
	},
	{
		Name: "an image whose tag went to a later one is said to come from no registry",
		File: adapterImages,
		Old:  "		return found.Descriptor.Digest.String()\n	}\n",
		New:  "	}\n",
		Test: digestOf + "whose_tag_has_another_image",
	},
	{
		Name: "an image that was pulled by its digest is said to have a tag",
		File: adapterImages,
		Old:  `return strings.Contains(name, "@")`,
		New:  "return false",
		Test: "TestAPullIsOfOneImage",
	},
	{
		Name: "the digest of another tag is given for the one that was asked",
		File: adapterImages,
		Old:  "reference.TagNameOnly(named).String()",
		New:  "reference.TagNameOnly(reference.TrimNamed(named)).String()",
		Test: "TestADigestIsAskedOfOneTag",
	},
	{
		Name: "an image that goes away leaves nobody the list of the others",
		File: adapterImages,
		Old:  "			continue // it went after the list was made",
		New:  "			return nil, err",
		Test: "TestEachImageIsListed",
	},
	{
		Name: "an image in use is told as a name that is taken",
		File: adapterImages,
		Old:  "	if err != nil && !cerrdefs.IsConflict(err) {",
		New:  "	if err != nil || cerrdefs.IsConflict(err) {",
		Test: "TestAnImageInUseStays",
	},
	{
		Name: "a credential that a registry refuses is sent again and again",
		File: adapterPull,
		Old:  "cerrdefs.IsNotFound(err), cerrdefs.IsUnauthorized(err),",
		New:  "cerrdefs.IsNotFound(err),",
		Test: triedAgain + "the_credential_is_refused",
	},
	{
		Name: "a registry that is away for a moment fails a pull",
		File: adapterPull,
		Old:  "attempt == pullAttempts",
		New:  "attempt == 1",
		Test: triedAgain + "the_registry_is_away_for_a_moment",
	},
	{
		Name: "a pull that fails in the middle is taken for one that ended",
		File: adapterPull,
		Old:  "		if err := news.Wait(ctx); err != nil {",
		New:  "		if err := news.Wait(ctx); err != nil && false {",
		Test: triedAgain + "the_network_fails_in_the_middle",
	},
	{
		Name: "a registry that is away is taken for an engine that is",
		File: adapterErrors,
		Old:  "	if cerrdefs.IsUnavailable(err) && !lost(err) {",
		New:  "	if false {",
		Test: errorMeans + "the_registry_is_away",
	},
	{
		Name: "an engine that goes away in the middle of an answer is not told as away",
		File: adapterErrors,
		Old:  "errors.Is(err, io.ErrUnexpectedEOF)",
		New:  "errors.Is(err, io.ErrClosedPipe)",
		Test: errorMeans + "Docker_went_away_in_the_middle",
	},
	{
		Name: "an engine with an API of no use is connected to",
		File: adapterEngine,
		Old:  "client.PingOptions{NegotiateAPIVersion: true}",
		New:  "client.PingOptions{}",
		Test: "TestADockerThatIsOfNoUseIsToldFromOneThatIsNotThere/it_speaks_an_API_that_is_old",
	},
	{
		Name: "a version is compared as a text, where 9 is over 10",
		File: adapterFloor,
		Old:  "	order := slices.Compare(found, floor)",
		New:  "	order := map[bool]int{true: 1}[version > Floor]\n	_ = slices.Compare(found, floor)",
		Test: floorTold + "29.9.9",
	},
	{
		Name: "a candidate passes for the release that comes after it",
		File: adapterFloor,
		Old:  "order == 0 && !candidate",
		New:  "order == 0 && (true || candidate)",
		Test: floorTold + "29.10.1-rc.1",
	},
	{
		Name: "an engine that refuses every right is said to give them to a job",
		File: adapterFacts,
		Old:  "	if !facts.Remapped {",
		New:  "	if true {",
		Test: "TestARemappedEngineHasNoWallYet",
	},
	{
		Name: "a call that ended with its context is told as an engine that is away",
		File: adapterErrors,
		Old:  "err == nil || ended == nil",
		New:  "true",
		Test: "TestACallEndsWithItsContext/Image_before_the_answer,_with_a_cause",
	},
	{
		Name: "a pull that is left goes on until its pause ends",
		File: adapterPull,
		Old:  "		case <-ctx.Done():\n			return fmt.Errorf(\"pull %s: %w\", ref, ctx.Err())\n",
		New:  "",
		Test: "TestAPullIsLeftInItsPause",
	},
	{
		Name: "an engine that runs as root is said not to",
		File: adapterFacts,
		Old:  "return one.Name == name",
		New:  "return one.Name == name || len(one.Options) > 0",
		Test: "TestAnOptionOfSecurityIsReadByItsName",
	},
	{
		Name: "any container passes for the one of a controller",
		File: adapterSelf,
		Old:  `found.Config == nil || found.Config.Labels[labelController] != "true"`,
		New:  "found.Config == nil",
		Test: ownContainer + "in_one_with_no_label",
	},
	{
		Name: "our own container is not found where its files are on a disk of theirs",
		File: adapterSelf,
		Old:  "containerFile.FindStringSubmatch(fields[3])",
		New:  `containerFile.FindStringSubmatch(strings.TrimPrefix(fields[3], "/"))`,
		Test: ownContainer + "with_its_files_on_a_disk",
	},
	{
		Name: "of two containers the first passes for our own",
		File: adapterSelf,
		Old:  `		if id != "" && id != found[1] {`,
		New:  "		if id != \"\" {\n			continue\n		}\n		if false {",
		Test: ownContainer + "with_the_files_of_two_containers",
	},
	{
		Name: "a controller that stays down is said to come back",
		File: adapterSelf,
		Old:  "== container.RestartPolicyAlways",
		New:  "!= container.RestartPolicyDisabled",
		Test: ownContainer + "with_a_file_of_the_operator",
	},
	{
		Name: "our own image has the digest that another registry gives it",
		File: adapterSelf,
		Old:  "e.imageBy(ctx, found.Image, found.Config.Image)",
		New:  "e.Image(ctx, found.Image)",
		Test: ownContainer + "with_the_three_files_of_Docker",
	},
}
