// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

func init() { List = append(List, imageFiles...) }

const (
	layout = "build/oci/layout.go"
	layers = "build/oci/files.go"
)

// imageFiles is what would let an image that nobody built be taken for ours.
var imageFiles = []Fault{
	{
		Name: "a blob is given out with other bytes than those of its digest",
		File: layout,
		Old:  `got != d.Digest {`,
		New:  `got == "" {`,
		Test: "TestABlobIsWhatItsDigestSays",
	},
	{
		Name: "a text with no end is read whole",
		File: layout,
		Old:  "	if b.size > maxText {",
		New:  "	if false {",
		Test: "TestATextHasALimit",
	},
	{
		Name: "a program that a later layer replaced is told as the one of the image",
		File: layers,
		Old:  "	maps.Copy(below, own)",
		New:  "	maps.Copy(own, below)\n	maps.Copy(below, own)",
		Test: "TestTheLastLayerWins",
	},
	{
		Name: "a file that a later layer removed is told as one of the image",
		File: layers,
		Old:  "gone.has(name) || above(own, name) != \"\"",
		New:  "false",
		Test: "TestALayerHidesWhatIsBelow",
	},
	{
		Name: "a removal of no file hides all that the image has",
		File: layers,
		Old:  `of == "" || of == "." || of == ".."`,
		New:  "false",
		Test: "TestALayerWithNoOneMeaningIsRefused/the_removal_of_the_folder_above",
	},
	{
		Name: "an image is told by a layer that its settings do not name",
		File: layers,
		Old:  `got != plain {`,
		New:  `got == "" {`,
		Test: "TestTheSettingsAreOfTheirImage/another_layer",
	},
	{
		Name: "a layer writes outside the root of its image",
		File: layers,
		Old:  `	if clean == ".." || strings.HasPrefix(clean, "../") {`,
		New:  "	if false {",
		Test: "TestAPathThatLeavesTheRootIsRefused",
	},
	{
		Name: "a private registry gives its image to whoever asks",
		File: "build/oci/serve.go",
		Old:  `user != "" && (name != user || given != password) {`,
		New:  `len(name)+len(given) < 0 {`,
		Test: "TestAPullWithNoCredentialIsRefused",
	},
}
