// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import "time"

// Notice is how a scale set hears of what became of a job.
type Notice int

const (
	// Untold tells the set nothing.
	Untold Notice = iota
	// NextPoll leaves the poll in progress as it is: the message comes
	// with the next one, or with whatever else ends this one.
	NextPoll
	// AtOnce answers the poll in progress.
	AtOnce
)

// Hosted is which jobs GitHub runs on machines of its own, among those that ask
// for a label of these machines and that a scale set may serve too.
type Hosted int

const (
	// HostedAlways runs every one there.
	HostedAlways Hosted = iota
	// HostedWithNoRoom runs there those that no set has room for.
	HostedWithNoRoom
	// HostedNever leaves them all to the sets.
	HostedNever
)

// Behavior is what a test may change of GitHub: what it has changed by
// itself, what nobody has measured, and how long it takes. marks.go says
// what each field rests on. A test begins from Measured.
type Behavior struct {
	// Hold is how long a poll with nothing to tell waits for its empty
	// answer.
	Hold time.Duration
	// RaiseDelivers brings a job that was queued while its set announced
	// zero, once the set announces more. Without it the job is lost.
	RaiseDelivers bool
	// OpensAtZero says at an opening that no job is assigned, whatever
	// the set has.
	OpensAtZero bool
	// MostRoomFirst gives a job to the set with the most room. Without
	// it, the set that was made first is filled first. Either way those of
	// the repository come before those of its owners.
	MostRoomFirst bool
	// Hosted is who gets a job that asks for a label of GitHub's own machines
	// while a set holds that label.
	Hosted Hosted
	// DropsLabels keeps only the name of a set as its label.
	DropsLabels bool

	// Started tells that a runner took a job.
	Started Notice
	// Completed tells that a job which ran has ended.
	Completed Notice

	// Lapse is how long an assigned job waits for a runner before it is
	// taken back, and Return how long after that it is given again.
	Lapse, Return time.Duration
	// Returns is how many times a job goes back before GitHub ends it.
	Returns int
	// QueueLimit is how long a job may wait to be assigned.
	QueueLimit time.Duration

	// Connect is the time from the start of a runner until it can take a
	// job.
	Connect time.Duration
	// Lost is how long a job goes on being shown as running when its
	// runner has gone without a word.
	Lost time.Duration
	// RemovesBusy removes a runner in the middle of its job, which goes on.
	RemovesBusy bool

	// SessionLife is how long a session with no poll keeps its set from
	// another one.
	SessionLife time.Duration
	// QueueTokenLife is how long the token of a session's queue serves.
	QueueTokenLife time.Duration
	// TenantLife is how long the token of the Actions service serves.
	TenantLife time.Duration
}

// Measured is GitHub as it was last seen, with what nobody measured
// assumed.
func Measured() Behavior {
	return Behavior{
		Hold:           50300 * time.Millisecond,
		RaiseDelivers:  true,
		Hosted:         HostedAlways,
		Started:        NextPoll,
		Completed:      Untold,
		Lapse:          300400 * time.Millisecond,
		Return:         500 * time.Millisecond,
		Returns:        3,
		QueueLimit:     24 * time.Hour,
		Connect:        8 * time.Second,
		Lost:           10 * time.Minute,
		SessionLife:    50 * time.Second,
		QueueTokenLife: time.Hour,
		TenantLife:     time.Hour,
	}
}
