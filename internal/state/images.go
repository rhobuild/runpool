// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// Image is one that jobs run in, or that waits to be it, or was it. One digest
// that is asked by two names is two images here.
type Image struct {
	Reference         string    // the name that it is asked by, as the configuration writes it
	Digest            string    // what that name had when it was asked
	RunnerVersion     string    // of the runner in it, or none until it is known
	RunnerPublishedAt time.Time // or zero when its age does not matter

	State     ImageState
	StateAt   time.Time // when it was last given, which for a failed image is its last trial
	ErrorInfo           // why it failed, or what is wrong with one that did not

	CheckPassedAt            time.Time // its last good check on this machine, and none once it failed
	ConsecutiveStartFailures int       // the last starts in it, as many as failed in a row

	RunnerEOLAt     time.Time // when GitHub gives no more jobs to its runner
	RunnerEOLSource EOLSource // who says so, or none until somebody was asked
}

// ImageState is what an image is among those of its name. Only the last one can be
// of several.
type ImageState string

const (
	ImageCandidate ImageState = "candidate" // it waits for its check, or for its time
	ImageCurrent   ImageState = "current"   // new jobs start in it
	ImagePrevious  ImageState = "previous"  // the way back, until the current one has finished a job
	ImageFailed    ImageState = "failed"    // its check or its starts failed, and it may be tried again
	ImageRetiring  ImageState = "retiring"  // no job starts in it any more, and the engine may still have it
)

// EOLSource is who says when the version of the runner in an image is at its end of
// life, from which on GitHub gives it no more jobs.
type EOLSource string

const (
	EOLFromGitHub  EOLSource = "github"  // a time of zero says that there is no newer version
	EOLFromRunpool EOLSource = "runpool" // reckoned from the next version, since GitHub does not answer
)

// Images gives every image that Runpool may have pulled, by its name and digest.
func (v *View) Images() ([]Image, error) {
	rows, err := v.q.Images(v.ctx)
	if err != nil {
		return nil, err
	}
	images := make([]Image, len(rows))
	for i, row := range rows {
		images[i] = Image{
			Reference: row.Reference, Digest: row.Digest,
			RunnerVersion: row.RunnerVersion, RunnerPublishedAt: moment(row.RunnerPublishedAt),
			State: ImageState(row.State), StateAt: moment(row.StateAt), ErrorInfo: errorInfoOfImage(row),
			CheckPassedAt: moment(row.CheckPassedAt), ConsecutiveStartFailures: int(row.ConsecutiveStartFailures),
			RunnerEOLAt: moment(row.RunnerEOLAt), RunnerEOLSource: EOLSource(row.RunnerEOLSource),
		}
	}
	return images, nil
}

func errorInfoOfImage(row sqlitedb.RunnerImage) ErrorInfo {
	return ErrorInfo{Code: row.ErrorCode, Message: row.ErrorMessage, Since: moment(row.ErrorSince)}
}

// ProposeImage keeps the digest that a name has now, before anybody pulls it. It
// is a new candidate, unless it has a state already and is not retiring. The previous
// one keeps its own too: it is the way back until MakeImageCurrent changes that, and it
// passed its check. Whatever else waited or failed is retired, since the name is not
// of it any more.
func (tx *Tx) ProposeImage(reference, digest, runnerVersion string, runnerPublished time.Time) error {
	row, err := tx.image(reference, digest)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	for _, state := range []ImageState{ImageCandidate, ImageFailed} {
		if ImageState(row.State) == state {
			continue
		}
		if err := tx.retireImage(reference, state); err != nil {
			return err
		}
	}
	switch ImageState(row.State) {
	case ImageCandidate, ImageCurrent, ImagePrevious, ImageFailed:
		return nil
	case ImageRetiring: // it begins again, with nothing known of it
	}
	return tx.setImageState(sqlitedb.RunnerImage{
		Reference: reference, Digest: digest, RunnerVersion: runnerVersion, RunnerPublishedAt: stamp(runnerPublished)}, ImageCandidate)
}

// RecordImageCheckPassed keeps that an image passed its check on this machine, and
// which version its runner says that it is.
func (tx *Tx) RecordImageCheckPassed(reference, digest, runnerVersion string) error {
	row, err := tx.image(reference, digest)
	if err != nil {
		return err
	}
	row.CheckPassedAt, row.RunnerVersion = stamp(tx.now), runnerVersion
	return tx.saveImage(row)
}

// FailImage keeps why a candidate cannot be the current image, or why one that
// failed still cannot. The current one stays.
func (tx *Tx) FailImage(reference, digest, code, message string) error {
	row, err := tx.image(reference, digest, ImageCandidate, ImageFailed)
	if err != nil {
		return err
	}
	return tx.keepFailedImage(row, code, message)
}

// MakeImageCurrent has new jobs start in an image that passed its check. The way
// back from it is the last image that finished a job: the one that was current, or
// the one before that if this had not finished any. When that one is the image
// itself, whose name has it again, there is no other.
func (tx *Tx) MakeImageCurrent(reference, digest string) error {
	row, err := tx.image(reference, digest, ImageCandidate, ImagePrevious, ImageFailed)
	if err != nil {
		return err
	}
	if row.CheckPassedAt == 0 {
		return fmt.Errorf("%w: %s with %s has not passed its check", ErrWrongState, reference, digest)
	}
	if err := tx.keepWayBack(reference); err != nil {
		return err
	}
	// What failed is older than this one, or is this one.
	if err := tx.retireImage(reference, ImageFailed); err != nil {
		return err
	}
	row.ErrorCode, row.ErrorMessage, row.ErrorSince, row.ConsecutiveStartFailures = "", "", 0, 0
	return tx.setImageState(row, ImageCurrent)
}

// keepWayBack makes room for another current image. A previous one is there only
// until the current one finishes a job, so then this one finished none, and is
// retired. With no previous one it is the way back, whatever it did.
func (tx *Tx) keepWayBack(reference string) error {
	current, err := tx.imageIn(reference, ImageCurrent)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.imageIn(reference, ImagePrevious)
	if errors.Is(err, ErrNotFound) {
		return tx.setImageState(current, ImagePrevious)
	}
	if err != nil {
		return err
	}
	return tx.retireImage(reference, ImageCurrent)
}

// ReturnToPreviousImage keeps why the current image failed, and makes the previous
// one current again. It names the one that failed, since another may be current by
// then. Without a previous one the error is ErrNotFound, and nothing changes.
func (tx *Tx) ReturnToPreviousImage(reference, digest, code, message string) error {
	failed, err := tx.image(reference, digest, ImageCurrent)
	if err != nil {
		return err
	}
	previous, err := tx.imageIn(reference, ImagePrevious)
	if err != nil {
		return err
	}
	if err := tx.keepFailedImage(failed, code, message); err != nil {
		return err
	}
	previous.ConsecutiveStartFailures = 0
	return tx.setImageState(previous, ImageCurrent)
}

// keepFailedImage keeps one failed image for a name, and retires the one before it.
func (tx *Tx) keepFailedImage(row sqlitedb.RunnerImage, code, message string) error {
	if err := tx.changeImageError(&row, code, message); err != nil {
		return err
	}
	if err := tx.retireImage(row.Reference, ImageFailed); err != nil {
		return err
	}
	row.CheckPassedAt = 0
	return tx.setImageState(row, ImageFailed)
}

// RecordImageStartFailure counts a start that failed, and gives how many did so in
// a row.
func (tx *Tx) RecordImageStartFailure(reference, digest string) (failures int, err error) {
	row, err := tx.image(reference, digest)
	if err != nil {
		return 0, err
	}
	row.ConsecutiveStartFailures++
	return int(row.ConsecutiveStartFailures), tx.saveImage(row)
}

// RecordImageStart is of a start in an image that went well. It ends the failures in
// a row.
func (tx *Tx) RecordImageStart(reference, digest string) error {
	row, err := tx.image(reference, digest)
	if err != nil {
		return err
	}
	row.ConsecutiveStartFailures = 0
	return tx.saveImage(row)
}

// RecordImageJobFinished is of a job that finished. When its image is the current
// one there is no need of a way back from it, and the previous one is retired.
func (tx *Tx) RecordImageJobFinished(reference, digest string) error {
	row, err := tx.image(reference, digest)
	if err != nil || ImageState(row.State) != ImageCurrent {
		return err
	}
	return tx.retireImage(reference, ImagePrevious)
}

// RecordRunnerEOL keeps when the version of the runner in an image is at its end of
// life, and who says so.
func (tx *Tx) RecordRunnerEOL(reference, digest string, at time.Time, source EOLSource) error {
	row, err := tx.image(reference, digest)
	if err != nil {
		return err
	}
	row.RunnerEOLAt, row.RunnerEOLSource = stamp(at), string(source)
	return tx.saveImage(row)
}

// SetImageError says what is wrong with an image that keeps its state all the same,
// as when the engine lost it and the registry does not give it again. A failed one
// has its own reason, which FailImage changes.
func (tx *Tx) SetImageError(reference, digest, code, message string) error {
	row, err := tx.image(reference, digest, ImageCandidate, ImageCurrent, ImagePrevious)
	if err != nil {
		return err
	}
	if err := tx.changeImageError(&row, code, message); err != nil {
		return err
	}
	return tx.saveImage(row)
}

// ClearImageError ends what SetImageError said.
func (tx *Tx) ClearImageError(reference, digest string) error {
	row, err := tx.image(reference, digest, ImageCandidate, ImageCurrent, ImagePrevious)
	if err != nil {
		return err
	}
	row.ErrorCode, row.ErrorMessage, row.ErrorSince = "", "", 0
	return tx.saveImage(row)
}

// changeImageError says in the row what is wrong with an image now. Its caller writes
// the row.
func (tx *Tx) changeImageError(row *sqlitedb.RunnerImage, code, message string) error {
	info, err := ErrorInfo{Code: code, Message: message}.after(errorInfoOfImage(*row), tx.now)
	row.ErrorCode, row.ErrorMessage, row.ErrorSince = info.Code, info.Message, stamp(info.Since)
	return err
}

// RetireImages retires every image of a name, once nobody asks by it.
func (tx *Tx) RetireImages(reference string) error {
	for _, state := range []ImageState{ImageCandidate, ImageCurrent, ImagePrevious, ImageFailed} {
		if err := tx.retireImage(reference, state); err != nil {
			return err
		}
	}
	return nil
}

// ForgetImage ends the record of an image that is retiring. It comes after the
// engine has removed it, or it would stay there with nobody to know whose it is. One
// that stays there for another name is forgotten for this one all the same.
func (tx *Tx) ForgetImage(reference, digest string) error {
	if _, err := tx.image(reference, digest, ImageRetiring); err != nil {
		return err
	}
	return tx.q.DeleteImage(tx.ctx, sqlitedb.DeleteImageParams{Reference: reference, Digest: digest})
}

// image reads one that has to be in one of some states, or in any.
func (tx *Tx) image(reference, digest string, states ...ImageState) (sqlitedb.RunnerImage, error) {
	row, err := tx.q.Image(tx.ctx, sqlitedb.ImageParams{Reference: reference, Digest: digest})
	if errors.Is(err, sql.ErrNoRows) {
		return row, fmt.Errorf("%w: the image %s with %s", ErrNotFound, reference, digest)
	}
	if err == nil && len(states) > 0 && !slices.Contains(states, ImageState(row.State)) {
		return row, fmt.Errorf("%w: the image %s with %s is %s", ErrWrongState, reference, digest, row.State)
	}
	return row, err
}

// imageIn reads the one that a name has in a state of which there is only one.
func (tx *Tx) imageIn(reference string, state ImageState) (sqlitedb.RunnerImage, error) {
	row, err := tx.q.ImageIn(tx.ctx, sqlitedb.ImageInParams{Reference: reference, State: string(state)})
	if errors.Is(err, sql.ErrNoRows) {
		return row, fmt.Errorf("%w: no image of %s is %s", ErrNotFound, reference, state)
	}
	return row, err
}

// setImageState gives an image its state. SQLite refuses a second image of the name
// in a state of which there is only one, and the change ends there.
func (tx *Tx) setImageState(row sqlitedb.RunnerImage, state ImageState) error {
	row.State, row.StateAt = string(state), stamp(tx.now)
	return tx.saveImage(row)
}

func (tx *Tx) saveImage(row sqlitedb.RunnerImage) error {
	return tx.q.SaveImage(tx.ctx, sqlitedb.SaveImageParams(row))
}

// retireImage retires the one that a name has in a state, if there is one. It keeps
// its row until ForgetImage, and has nothing left to tell.
func (tx *Tx) retireImage(reference string, state ImageState) error {
	return tx.q.RetireImage(tx.ctx, sqlitedb.RetireImageParams{
		Now: stamp(tx.now), Reference: reference, State: string(state)})
}
