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
	Reference   string    // the name that it is asked by, as the configuration writes it
	Digest      string    // what that name had when it was asked
	Version     string    // of the runner in it, or none until it is known
	PublishedAt time.Time // that version, or zero when its age does not matter

	State   ImageState
	StateAt time.Time // when it was last given, which for a refused image is its last trial
	Trouble           // why it was refused, or what is wrong with one that was not

	ProvedAt time.Time // its last proof on this machine, and none once it is refused
	Failures int       // the last starts in it, as many as failed in a row

	EndsAt     time.Time // when GitHub gives no more jobs to the runner in it
	EndsSource EndSource // who says so, or none until somebody was asked
}

// ImageState is the place of an image among those of its name. Only the last one
// can have several.
type ImageState string

const (
	ImageCandidate ImageState = "candidate" // it waits for its proof, or for its time
	ImageInForce   ImageState = "in_force"  // new jobs start in it
	ImagePrevious  ImageState = "previous"  // the way back, until the one in force has finished a job
	ImageRefused   ImageState = "refused"   // it failed, and may be tried again
	ImageLeaving   ImageState = "leaving"   // no job starts in it any more, and the engine may still have it
)

// EndSource is who says when the runner of an image ends.
type EndSource string

const (
	EndByGitHub EndSource = "github"  // a time of zero says that there is no newer version
	EndCounted  EndSource = "counted" // from the next version, since GitHub does not answer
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
			Version: row.Version, PublishedAt: moment(row.PublishedAt),
			State: ImageState(row.State), StateAt: moment(row.StateAt), Trouble: troubleOf(row),
			ProvedAt: moment(row.ProvedAt), Failures: int(row.Failures),
			EndsAt: moment(row.EndsAt), EndsSource: EndSource(row.EndsSource),
		}
	}
	return images, nil
}

func troubleOf(row sqlitedb.RunnerImage) Trouble {
	return Trouble{Code: row.TroubleCode, Text: row.TroubleText, Since: moment(row.TroubleSince)}
}

// ProposeImage keeps the digest that a name has now, before anybody pulls it. It
// is a new candidate, unless it has a place already. The previous one keeps its
// own too: it is the way back until PutInForce takes it from there, and it was
// proved. Whatever else waited or was refused leaves, since the name is not of
// it any more.
func (tx *Tx) ProposeImage(reference, digest, version string, published time.Time) error {
	row, err := tx.image(reference, digest)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	for _, state := range []ImageState{ImageCandidate, ImageRefused} {
		if ImageState(row.State) == state {
			continue
		}
		if err := tx.imageLeaves(reference, state); err != nil {
			return err
		}
	}
	switch ImageState(row.State) {
	case ImageCandidate, ImageInForce, ImagePrevious, ImageRefused:
		return nil
	case ImageLeaving: // it begins again, with nothing known of it
	}
	return tx.placeImage(sqlitedb.RunnerImage{
		Reference: reference, Digest: digest, Version: version, PublishedAt: stamp(published)}, ImageCandidate)
}

// ImageProved keeps that an image passed its proof on this machine, and which
// version its runner says that it is.
func (tx *Tx) ImageProved(reference, digest, version string) error {
	row, err := tx.image(reference, digest)
	if err != nil {
		return err
	}
	row.ProvedAt, row.Version = stamp(tx.now), version
	return tx.saveImage(row)
}

// ImageRefused keeps why a candidate cannot be put in force, or why one that was
// refused still cannot. The one in force stays.
func (tx *Tx) ImageRefused(reference, digest, code, text string) error {
	row, err := tx.image(reference, digest, ImageCandidate, ImageRefused)
	if err != nil {
		return err
	}
	return tx.refuseImage(row, code, text)
}

// PutInForce has new jobs start in an image that was proved. The way back from
// it is the last image that finished a job: the one that was in force, or the
// one before that if this had not finished any. When that one is the image
// itself, whose name has it again, there is no other.
func (tx *Tx) PutInForce(reference, digest string) error {
	row, err := tx.image(reference, digest, ImageCandidate, ImagePrevious, ImageRefused)
	if err != nil {
		return err
	}
	if row.ProvedAt == 0 {
		return fmt.Errorf("%w: %s with %s was not proved", ErrWrongState, reference, digest)
	}
	if err := tx.keepWayBack(reference); err != nil {
		return err
	}
	// What was refused is older than what takes its place, or is this one.
	if err := tx.imageLeaves(reference, ImageRefused); err != nil {
		return err
	}
	row.TroubleCode, row.TroubleText, row.TroubleSince, row.Failures = "", "", 0, 0
	return tx.placeImage(row, ImageInForce)
}

// keepWayBack makes room for another image in force. A previous one is there
// only until the one in force finishes a job, so then this one finished none, and
// leaves. With no previous one it is the way back, whatever it did.
func (tx *Tx) keepWayBack(reference string) error {
	present, err := tx.imageIn(reference, ImageInForce)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.imageIn(reference, ImagePrevious)
	if errors.Is(err, ErrNotFound) {
		return tx.placeImage(present, ImagePrevious)
	}
	if err != nil {
		return err
	}
	return tx.imageLeaves(reference, ImageInForce)
}

// BackToPrevious refuses the image in force and puts the previous one back. It
// names the one that failed, since another may be in force by then. Without a
// previous one the error is ErrNotFound, and nothing changes.
func (tx *Tx) BackToPrevious(reference, digest, code, text string) error {
	failed, err := tx.image(reference, digest, ImageInForce)
	if err != nil {
		return err
	}
	former, err := tx.imageIn(reference, ImagePrevious)
	if err != nil {
		return err
	}
	if err := tx.refuseImage(failed, code, text); err != nil {
		return err
	}
	former.Failures = 0
	return tx.placeImage(former, ImageInForce)
}

// refuseImage keeps one refused image for a name, in the place of the last one.
func (tx *Tx) refuseImage(row sqlitedb.RunnerImage, code, text string) error {
	if err := tx.troubleImage(&row, code, text); err != nil {
		return err
	}
	if err := tx.imageLeaves(row.Reference, ImageRefused); err != nil {
		return err
	}
	row.ProvedAt = 0
	return tx.placeImage(row, ImageRefused)
}

// ImageFailed counts a start that failed, and gives how many did so in a row.
func (tx *Tx) ImageFailed(reference, digest string) (failures int, err error) {
	row, err := tx.image(reference, digest)
	if err != nil {
		return 0, err
	}
	row.Failures++
	return int(row.Failures), tx.saveImage(row)
}

// ImageWorked keeps that a job began, so the starts that failed before it are no
// longer in a row.
func (tx *Tx) ImageWorked(reference, digest string) error {
	row, err := tx.image(reference, digest)
	if err != nil {
		return err
	}
	row.Failures = 0
	return tx.saveImage(row)
}

// ImageFinished is of a job that finished. When its image is in force there is
// no need of a way back from it, and the previous one leaves.
func (tx *Tx) ImageFinished(reference, digest string) error {
	row, err := tx.image(reference, digest)
	if err != nil || ImageState(row.State) != ImageInForce {
		return err
	}
	return tx.imageLeaves(reference, ImagePrevious)
}

// ImageEnds keeps when the runner of an image ends, and who says so.
func (tx *Tx) ImageEnds(reference, digest string, at time.Time, source EndSource) error {
	row, err := tx.image(reference, digest)
	if err != nil {
		return err
	}
	row.EndsAt, row.EndsSource = stamp(at), string(source)
	return tx.saveImage(row)
}

// ImageTrouble says what is wrong with an image that has its place all the same,
// as when the engine lost it and the registry does not give it again. A refused
// one has its own reason, which ImageRefused changes.
func (tx *Tx) ImageTrouble(reference, digest, code, text string) error {
	row, err := tx.image(reference, digest, ImageCandidate, ImageInForce, ImagePrevious)
	if err != nil {
		return err
	}
	if err := tx.troubleImage(&row, code, text); err != nil {
		return err
	}
	return tx.saveImage(row)
}

// ImageMended ends what ImageTrouble said.
func (tx *Tx) ImageMended(reference, digest string) error {
	row, err := tx.image(reference, digest, ImageCandidate, ImageInForce, ImagePrevious)
	if err != nil {
		return err
	}
	row.TroubleCode, row.TroubleText, row.TroubleSince = "", "", 0
	return tx.saveImage(row)
}

// troubleImage changes the row alone, which its caller writes.
func (tx *Tx) troubleImage(row *sqlitedb.RunnerImage, code, text string) error {
	t, err := Trouble{Code: code, Text: text}.after(troubleOf(*row), tx.now)
	row.TroubleCode, row.TroubleText, row.TroubleSince = t.Code, t.Text, stamp(t.Since)
	return err
}

// RetireImages has every image of a name leave, once nobody asks by it.
func (tx *Tx) RetireImages(reference string) error {
	for _, state := range []ImageState{ImageCandidate, ImageInForce, ImagePrevious, ImageRefused} {
		if err := tx.imageLeaves(reference, state); err != nil {
			return err
		}
	}
	return nil
}

// ForgetImage ends the record of an image that leaves. It comes after the engine
// has removed it, or it would stay there with nobody to know whose it is. One
// that stays there for another name is forgotten for this one all the same.
func (tx *Tx) ForgetImage(reference, digest string) error {
	if _, err := tx.image(reference, digest, ImageLeaving); err != nil {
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

// placeImage gives an image its state, which has to be free. SQLite refuses a
// second one, and the change ends there.
func (tx *Tx) placeImage(row sqlitedb.RunnerImage, state ImageState) error {
	row.State, row.StateAt = string(state), stamp(tx.now)
	return tx.saveImage(row)
}

func (tx *Tx) saveImage(row sqlitedb.RunnerImage) error {
	return tx.q.SaveImage(tx.ctx, sqlitedb.SaveImageParams(row))
}

// imageLeaves has the one that a name has in a state leave, if there is one. It
// keeps its row until ForgetImage, and has nothing left to tell.
func (tx *Tx) imageLeaves(reference string, state ImageState) error {
	return tx.q.ImageLeaves(tx.ctx, sqlitedb.ImageLeavesParams{
		Now: stamp(tx.now), Reference: reference, State: string(state)})
}
