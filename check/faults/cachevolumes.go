// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	volumeRows    = "internal/state/volumes.go"
	volumeKnown   = "TestWhatIsKnownOfAVolumeIsGivenBack"
	oneRunner     = "TestAVolumeHasOneRunner"
	oneRepository = "TestAVolumeIsOfOneRepository"
	noNameAgain   = "TestAFormerCopyGivesNoNameAgain"
	beforeItsOwn  = "TestARunnerTakesItsVolumeBeforeItsContainers"
	toNobody      = "TestAVolumeThatLeavesIsGivenToNobody"
)

func init() { List = append(List, cacheVolumes...) }

// cacheVolumes is what would give one volume to two runners or to two
// repositories, or one that is about to be removed.
var cacheVolumes = []Fault{
	{
		Name: "a cache volume is free while the containers of its runner are there",
		File: runnerLife,
		Old:  "row.State = string(to)",
		New: `row.State = string(to)
	if to == RunnerEnded {
		if err := tx.q.ReturnVolume(tx.ctx, sqlitedb.ReturnVolumeParams{UsedAt: stamp(tx.now), Runner: id}); err != nil {
			return err
		}
	}`,
		Test: oneRunner,
	},
	{
		Name: "a cache volume stays with a runner that is gone",
		File: runnerLife,
		Old:  "ReturnVolumeParams{UsedAt: stamp(tx.now), Runner: id}",
		New:  "ReturnVolumeParams{UsedAt: stamp(tx.now), Runner: -id}",
		Test: oneRunner,
	},
	{
		Name: "a cache volume was last used when its runner began",
		File: runnerLife,
		Old:  "ReturnVolumeParams{UsedAt: stamp(tx.now), Runner: id}",
		New:  "ReturnVolumeParams{Runner: id}",
		Test: volumeKnown,
	},
	{
		Name: "a runner that is gone takes a cache volume for ever",
		File: volumeRows,
		Old:  "tx.runnerIn(runner, RunnerCreating)",
		New:  "tx.runnerIn(runner, RunnerCreating, RunnerReady, RunnerOrdered, RunnerEnded, RunnerGone)",
		Test: beforeItsOwn,
	},
	{
		Name: "the repositories of an organization share a cache volume",
		File: volumeRows,
		Old:  "if address.Scope(set.Scope) != address.Repository {",
		New:  `if address.Scope(set.Scope) == "" {`,
		Test: oneRepository,
	},
	{
		Name: "a repository has the cache volume of another server",
		File: volumeRows,
		Old:  "FreeVolumeParams{Server: set.Server, Address: set.Address}",
		New:  `FreeVolumeParams{Server: "github.com", Address: set.Address}`,
		Test: oneRepository,
	},
	{
		Name: "a cache volume has a name by how many there are, which a former copy of the store gives again",
		File: volumeRows,
		Old:  `strings.ToLower(rand.Text()[:16]), err`,
		New: `func() string {
		all, _ := tx.Volumes()
		return strings.Repeat("a", len(all)+1)
	}(), err`,
		Test: noNameAgain,
	},
	{
		Name: "a repository that was renamed keeps its former address on its cache volume",
		File: volumeRows,
		Old:  "URL: set.URL, Runner: runner,",
		New:  "URL: address.Address{}.URL, Runner: runner,",
		Test: volumeKnown,
	},
	{
		Name: "a cache volume is forgotten under its runner",
		File: volumeRows,
		Old:  "if row.Leaving == 0 || row.Runner != 0 {",
		New:  "if row.Leaving == 0 {",
		Test: toNobody,
	},
	{
		Name: "a cache volume is forgotten while the next runner may get it",
		File: volumeRows,
		Old:  "if row.Leaving == 0 || row.Runner != 0 {",
		New:  "if row.Runner != 0 {",
		Test: toNobody,
	},
	{
		Name: "a word about a cache volume that is not there is lost with no sign",
		File: volumeRows,
		Old:  "if err == nil && found == 0 {",
		New:  "if err == nil && found < 0 {",
		Test: toNobody,
	},
	{
		Name: "a list of cache volumes that was cut is told as if there were none",
		File: volumeRows,
		Old: `rows, err := v.q.Volumes(v.ctx)
	if err != nil {
		return nil, err`,
		New: `rows, err := v.q.Volumes(v.ctx)
	if err != nil {
		return nil, nil`,
		Test: "TestAListThatIsCutEndsItsChange/volumes",
	},
}
