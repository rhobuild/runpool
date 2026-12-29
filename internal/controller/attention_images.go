// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/state"
)

const (
	// eolSoon is how long before the end of the runner of an image a person is told, when no other
	// image is on its way.
	eolSoon = 7 * 24 * time.Hour
	// arrives is how long the only image of a reference may be on its way before a person is told. A
	// large one takes some minutes on a slow line, and its check waits for room behind the jobs.
	arrives = 30 * time.Minute
	// asksAgain is how long whoever keeps the images may leave a registry that gave no answer.
	asksAgain = 61 * time.Minute
)

// images tells what is wrong with an image, or that a reference has none for long, and when GitHub
// gives the one in force no more jobs. One that nobody needs says nothing, and neither does one in which
// no job of its profiles works while they have no other: their scale sets say why.
func (j *judgement) images() {
	for _, one := range j.Images {
		if one.State == state.ImageRetiring || one.Code == runnerimage.ProfileInvalid && !j.leftOut(one) {
			continue
		}
		if j.fails(one.ErrorInfo) {
			j.imageError(one)
		} else if one.State == state.ImageCandidate && j.age(later(one.StateChangedAt, j.began())) >= arrives &&
			!j.comesOf(ofRunners...) && !j.serves(one.Reference) {
			j.tell(Attention{imagePending, one.Reference, "the only image of this name is still being pulled or checked, and no job runs " +
				"in it until it has passed (" + one.Digest + ")", one.StateChangedAt})
		}
		if one.State == state.ImageCurrent && !one.RunnerEOLAt.IsZero() {
			j.eol(one)
		}
	}
}

// leftOut says whether another image of the same name is in force in place of one.
func (j *judgement) leftOut(one state.Image) bool {
	return one.State != state.ImageCurrent && slices.ContainsFunc(j.Images, func(other state.Image) bool {
		return other.Reference == one.Reference && offers(other)
	})
}

// offers says whether an image is in force and its jobs work in it, or may: nobody could see that yet as one
// of its profiles. The machine is checked for them meanwhile.
func offers(one state.Image) bool {
	return (one.State == state.ImageCurrent || one.State == state.ImagePrevious) &&
		(one.Code == "" || one.Code == runnerimage.RegistryFailing || one.Code == runnerimage.ImageUnchecked)
}

// serves says whether a reference has an image in force, or the one before it.
func (j *judgement) serves(reference string) bool {
	return slices.ContainsFunc(j.Images, func(one state.Image) bool {
		return one.Reference == reference && (one.State == state.ImageCurrent || one.State == state.ImagePrevious)
	})
}

// fails says whether what is wrong with an image is told. A registry may be mended by itself, and so
// may what kept the machine from saying whether the image serves. An engine that does not answer has a
// name of its own, and so has a machine that no runner could be tried on.
func (j *judgement) fails(info state.ErrorInfo) bool {
	switch info.Code {
	case "":
		return false
	case runnerimage.ImageUnchecked:
		return j.outlasts(info.Since, patience, ofRunners...)
	case runnerimage.RegistryFailing, runnerimage.ImageMissing:
		return j.stands(info.Since, patience) && !j.unreached(info.Since, asksAgain)
	}
	return j.stands(info.Since, 0)
}

// imageError tells what is wrong with an image, or with what it shares with others: the registry that
// gives none of them, or the disks. These keep the jobs away too, and who measures them has said why.
// Once he says no more of them the image is pulled at once, but for one whose own pulls made the disk
// low again and again. That one waits for hours, with room on the disk, and is told by itself.
func (j *judgement) imageError(one state.Image) {
	what := part{"image", one.Reference}
	switch one.Code {
	case runnerimage.DiskLow:
		if i := slices.IndexFunc(j.all, func(t thing) bool { return t.Code == diskLow || t.Code == diskUnmeasured }); i >= 0 {
			j.tell(j.all[i].Attention, what)
		} else if j.stands(one.Since, patience) {
			j.tell(Attention{one.Code, one.Reference, one.Message + " (" + one.Digest + ")", one.Since})
		}
	case runnerimage.ImageUnchecked:
		// One that served goes on, and what the engine does not show keeps runners from starting too.
		if one.State == state.ImageCandidate || !j.tells(runnerimage.StartFailing) {
			j.tell(Attention{one.Code, one.Reference, one.Message + " (" + one.Digest + ")", one.Since})
		}
	case runnerimage.RegistryFailing:
		j.tell(Attention{one.Code, runnerimage.RegistryOf(one.Reference), one.Message, one.Since}, what)
	case runnerimage.ProfileInvalid:
		j.tell(Attention{one.Code, one.Reference, "another image of this name goes on in force, since no job works in this one: " +
			one.Message + " (" + one.Digest + ")", one.Since})
	default:
		j.tell(Attention{one.Code, one.Reference, one.Message + " (" + one.Digest + ")", one.Since})
	}
}

// eol tells of an image in force whose runner is at its end of life, or soon will be. It goes by the
// time of the reading, since the end comes also while nobody writes in the state.
func (j *judgement) eol(one state.Image) {
	end := one.RunnerEOLAt
	what := fmt.Sprintf("GitHub gives no jobs to the runner %s of this image from %s on", one.RunnerVersion, end.UTC().Format(time.DateOnly))
	if one.RunnerEOLSource == state.EOLFromRunpool {
		what += ", as Runpool reckons, since GitHub does not say"
	}
	switch soon := end.Add(-eolSoon); {
	case !j.At.Before(end):
		j.tell(Attention{runnerEOL, one.Reference, what + ": another image has to take its place", end})
	case !j.At.Before(soon) && !slices.ContainsFunc(j.Images, func(other state.Image) bool { return j.follows(other, one) }):
		j.tell(Attention{runnerEOLSoon, one.Reference, what + ", and no image with a newer one is on its way", soon})
	}
}

// follows says whether another image is on its way to take the place of one, and has a runner that
// lasts longer, or one that nobody has looked at yet.
func (j *judgement) follows(other, one state.Image) bool {
	return other.State == state.ImageCandidate && other.Reference == one.Reference && !j.fails(other.ErrorInfo) &&
		(other.RunnerEOLAt.IsZero() || other.RunnerEOLAt.After(one.RunnerEOLAt)) && other.RunnerVersion != one.RunnerVersion
}
