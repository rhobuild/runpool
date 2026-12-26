// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	images       = "internal/state/images.go"
	nowWaits     = "TestOnlyWhatTheNameHasNowWaits"
	wayBack      = "TestTheWayBackIsAnImageThatFinishedAJob"
	comesBack    = "TestTheFormerImageComesBack"
	lastTrial    = "TestARefusedImageSaysSinceWhenAndItsLastTrial"
	nextRefusal  = "TestARefusedImageGivesItsPlaceToTheNext"
	stepsInOrder = "TestAStepOutOfItsPlaceChangesNothing"
	knownImage   = "TestWhatIsKnownOfAnImageIsGivenBack"
)

func init() { List = append(List, runnerImages...) }

// runnerImages is what would start jobs in an image that nobody proved, lose the
// way back from one that fails, or leave one in the engine that nobody knows of.
var runnerImages = []Fault{
	{
		Name: "a refused image is still told after the name has another",
		File: images,
		Old:  "[]ImageState{ImageCandidate, ImageRefused} {",
		New:  "[]ImageState{ImageCandidate} {",
		Test: nowWaits,
	},
	{
		Name: "the image in force is a candidate again each time that its name is asked",
		File: images,
		Old:  "case ImageCandidate, ImageInForce, ImagePrevious, ImageRefused:",
		New:  "case ImageCandidate, ImagePrevious, ImageRefused:",
		Test: nowWaits,
	},
	{
		Name: "a name that goes back to the previous image leaves no way back until that has a new proof",
		File: images,
		Old:  "case ImageCandidate, ImageInForce, ImagePrevious, ImageRefused:",
		New:  "case ImageCandidate, ImageInForce, ImageRefused:",
		Test: wayBack,
	},
	{
		Name: "a refused image is a candidate again each time that its name is asked",
		File: images,
		Old:  "case ImageCandidate, ImageInForce, ImagePrevious, ImageRefused:",
		New:  "case ImageCandidate, ImageInForce, ImagePrevious:",
		Test: nowWaits,
	},
	{
		Name: "an image that comes back needs no new proof",
		File: images,
		Old:  "PublishedAt: stamp(published)}, ImageCandidate)",
		New:  "PublishedAt: stamp(published), ProvedAt: row.ProvedAt}, ImageCandidate)",
		Test: "TestAnImageThatComesBackBeginsAgain",
	},
	{
		Name: "the version of an image is the one that its publisher says",
		File: images,
		Old:  "row.ProvedAt, row.Version = stamp(tx.now), version",
		New:  "row.ProvedAt = stamp(tx.now)",
		Test: knownImage,
	},
	{
		Name: "jobs start in an image that nobody proved",
		File: images,
		Old:  "row.ProvedAt == 0 {",
		New:  "row.ProvedAt < 0 {",
		Test: stepsInOrder,
	},
	{
		Name: "an image that was refused keeps its proof",
		File: images,
		Old:  "	row.ProvedAt = 0\n",
		Test: lastTrial,
	},
	{
		Name: "a refused image is told when a newer one serves",
		File: images,
		Old:  "err := tx.imageLeaves(reference, ImageRefused); err != nil",
		New:  "err := error(nil); err != nil",
		Test: nextRefusal,
	},
	{
		Name: "a second image cannot be refused",
		File: images,
		Old:  "err := tx.imageLeaves(row.Reference, ImageRefused); err != nil",
		New:  "err := error(nil); err != nil",
		Test: nextRefusal,
	},
	{
		Name: "a refused image seems to be tried only once",
		File: images,
		Old:  "row.State, row.StateAt = string(state), stamp(tx.now)",
		New:  "if row.State != string(state) {\n		row.StateAt = stamp(tx.now)\n	}\n	row.State = string(state)",
		Test: lastTrial,
	},
	{
		Name: "an image that goes on failing seems to have begun now",
		File: images,
		Old:  ".after(troubleOf(*row), tx.now)",
		New:  ".after(Trouble{}, tx.now)",
		Test: "TestATroubleOfAnImageLeavesItInItsPlace",
	},
	{
		Name: "the way back leads to an image that ran no job, and the good one leaves",
		File: images,
		Old:  "	return tx.imageLeaves(reference, ImageInForce)\n",
		New:  "	if err := tx.imageLeaves(reference, ImagePrevious); err != nil {\n		return err\n	}\n	return tx.placeImage(present, ImagePrevious)\n",
		Test: wayBack,
	},
	{
		Name: "the previous image cannot be put in force when its name has it again",
		File: images,
		Old:  "tx.image(reference, digest, ImageCandidate, ImagePrevious, ImageRefused)",
		New:  "tx.image(reference, digest, ImageCandidate, ImageRefused)",
		Test: wayBack,
	},
	{
		Name: "a late job of another image ends the way back",
		File: images,
		Old:  "ImageState(row.State) != ImageInForce {",
		New:  `row.State == "" {`,
		Test: wayBack,
	},
	{
		Name: "an image that is in force again has the failures of its last turn",
		File: images,
		Old:  `row.TroubleSince, row.Failures = "", "", 0, 0`,
		New:  `row.TroubleSince = "", "", 0`,
		Test: comesBack,
	},
	{
		Name: "the former image comes back with failures of before",
		File: images,
		Old:  "	former.Failures = 0\n",
		Test: comesBack,
	},
	{
		Name: "three starts that fail among others that work are three in a row",
		File: images,
		Old:  "	row.Failures = 0\n",
		Test: comesBack,
	},
	{
		Name: "a late failure of one image refuses the one that is in force by then",
		File: images,
		Old:  "tx.image(reference, digest, ImageInForce)",
		New:  "tx.imageIn(reference, ImageInForce)",
		Test: stepsInOrder,
	},
	{
		Name: "an image with no way back from it is refused, and none is in force",
		File: images,
		Old: `	former, err := tx.imageIn(reference, ImagePrevious)
	if err != nil {
		return err
	}
	if err := tx.refuseImage(failed, code, text); err != nil {
		return err
	}
`,
		New: `	if err := tx.refuseImage(failed, code, text); err != nil {
		return err
	}
	former, err := tx.imageIn(reference, ImagePrevious)
	if err != nil {
		return err
	}
`,
		Test: "TestWithNoWayBackTheImageStays",
	},
	{
		Name: "GitHub said that an image has no end, and nobody seems to have asked",
		File: images,
		Old:  "row.EndsAt, row.EndsSource = stamp(at), string(source)",
		New:  "row.EndsAt = stamp(at)",
		Test: "TestAnImageWithNoNewerVersionHasNoEnd",
	},
	{
		Name: "a refused image loses its reason",
		File: images,
		Old: `	row, err := tx.image(reference, digest, ImageCandidate, ImageInForce, ImagePrevious)
	if err != nil {
		return err
	}
	row.TroubleCode, row.TroubleText, row.TroubleSince = "", "", 0
`,
		New: `	row, err := tx.image(reference, digest)
	if err != nil {
		return err
	}
	row.TroubleCode, row.TroubleText, row.TroubleSince = "", "", 0
`,
		Test: stepsInOrder,
	},
	{
		Name: "an image that leaves is forgotten while the engine has it",
		File: images,
		Old:  "	return tx.q.ImageLeaves(tx.ctx, sqlitedb.ImageLeavesParams{\n		Now: stamp(tx.now), Reference: reference, State: string(state)})",
		New:  "	row, err := tx.imageIn(reference, state)\n	if err != nil {\n		return nil\n	}\n	return tx.q.DeleteImage(tx.ctx, sqlitedb.DeleteImageParams{Reference: reference, Digest: row.Digest})",
		Test: "TestAnImageThatLeavesIsStillKnown",
	},
	{
		Name: "an image that nobody names any more stays when it is not in force",
		File: images,
		Old:  "[]ImageState{ImageCandidate, ImageInForce, ImagePrevious, ImageRefused} {",
		New:  "[]ImageState{ImageInForce} {",
		Test: "TestAnImageThatNobodyNamesGoes",
	},
	{
		Name: "an image that serves can be forgotten",
		File: images,
		Old:  "tx.image(reference, digest, ImageLeaving)",
		New:  "tx.image(reference, digest)",
		Test: stepsInOrder,
	},
	{
		Name: "a tag that moves leaves a row each day",
		File: images,
		Old:  "return tx.q.DeleteImage(tx.ctx, sqlitedb.DeleteImageParams{Reference: reference, Digest: digest})",
		New:  "return nil",
		Test: "TestATagThatMovesEachDayKeepsFewRows",
	},
}
