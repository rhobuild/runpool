// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

// What each behaviour of the simulator rests on. Measured names what saw the real GitHub do it: a
// test or a question of test/contract/githubactions, or a record of docs/adr. Assumed says where the
// rest comes from, and what nobody has seen. A behaviour has at least one of the two, and both when
// only a part was measured. Where a field of Behavior changes it, the field is named. One that is
// measured later changes its mark in the same change.
//
//   - Refuses a credential that it did not give.
//     Measured: TestInvalidCredentialFailsClosed.
//   - Accepts a secret for its own use and address alone.
//     Assumed: Nobody has measured it.
//   - Knows an App by the key that signs for it, for ten minutes at the most.
//     Assumed: docs.github.com, Generating a JSON Web Token for a GitHub App. Each question signs
//     in as an App with its key. What GitHub does with another key, or with a longer time, is not
//     measured.
//   - Gives an App no secret for an account where it is not installed.
//     Assumed: Nobody has measured it.
//   - Ends the token of the service an hour after it was given, by TenantLife.
//     Assumed: Nobody has measured it.
//   - Refuses with a 401 a token of the service that ended before its time.
//     Assumed: Nobody has measured it.
//   - Gives a repository and an organization a number that is no other's, and says whether a
//     repository is public.
//     Assumed: docs.github.com, REST API endpoints for repositories and for organizations.
//   - Keeps that number, and all that the address has, under a new name.
//     Assumed: docs.github.com, Renaming a repository and Renaming an organization, for the former
//     names, and docs.github.com, REST API endpoints for repositories and for organizations, where
//     a repository answers that it moved. That the sets, their runners and the secrets that were
//     given go along, and that a client registers by a former name, is not measured.
//   - Tells of an address to a person and to an App that is installed there.
//     Assumed: Here an App has every permission. Which ones each call takes is in docs.github.com,
//     REST API endpoints for self-hosted runner groups, and nobody has measured it.
//   - Tells of each group of an address whether it is open to all, and to public repositories, and
//     lists those that were chosen.
//     Measured: group-and-label.
//     Assumed: Measured for the list of those that were chosen, and that the number of a group is
//     the one that the Actions service gives. The rest is in docs.github.com, REST API endpoints
//     for self-hosted runner groups, but for the list of a group that is open to all: that it is
//     empty is not measured.
//   - Tells of each runner of an address whether it is online and whether it has a job.
//     Assumed: docs.github.com, REST API endpoints for self-hosted runners. When a runner that is
//     silent goes offline is not measured, and neither is whether its number is the one that the
//     Actions service gives: here it is another.
//   - Gives a list in pages of 30, or of up to 100 when it is asked to, with how many things there
//     are in all.
//     Assumed: docs.github.com, Using pagination in the REST API. The 30 and the count are in
//     docs.github.com, REST API endpoints for self-hosted runner groups, and in those for
//     self-hosted runners.
//   - Numbers the sets of each address from the first.
//     Assumed: The logs of the weekly contract show other numbers at each address. That a new
//     repository begins at 1 is read in github.com/vitalyiegorov/tart-runner-fleet/issues/144.
//   - Finds the default group in any case.
//     Measured: TestOrganizationDefaultGroupScaleSet.
//     Assumed: It is asked for in lower case alone. The case of another group is not measured.
//   - Makes the name of a set its label when it is given none.
//     Measured: TestScaleSetSystemLabel.
//     Assumed: The client sends the name as the label of a set that has none, so what GitHub does
//     by itself is not measured.
//   - Keeps the labels that a set is given, without its name.
//     Measured: TestObservationCustomLabelsAreReturnedWithoutName, forms-of-a-label.
//     Assumed: Here it takes every word, and any number of them. Measured for capitals, a dot, an
//     underscore, 64 characters, self-hosted, ARM64 and 20 labels on one set, but not whether the
//     capitals come back. Which words GitHub refuses is not measured.
//   - Refuses with a 400 a set whose name has more than 64 characters.
//     Measured: forms-of-a-label.
//     Assumed: The run 52209257889 of that question looked for the longest one, among names of
//     small letters, digits, dots and a hyphen. GitHub's refusal there says that a name has 64
//     characters or less and none of ", /, :, <, >, \, |, * and ?. Here it takes these too. What
//     GitHub does with one of them, and whether it counts characters or their bytes, is not
//     measured. The words of the refusal are the simulator's own.
//   - Accepts an update of the labels and changes none.
//     Measured: TestObservationScaleSetLabelsAreFixedAtCreation.
//   - Lets an update forbid a runner to update itself.
//     Measured: TestAnAdoptedScaleSetForbidsRunnerSelfUpdate.
//   - Refuses a second set of one name in a group, and not of one label.
//     Measured: TestObservationScaleSetsMayShareALabel.
//     Assumed: The refusal of the name is read in
//     github.com/vitalyiegorov/tart-runner-fleet/issues/144. That another group may have it is not
//     measured.
//   - Tells of a set that is made, listed or updated its name, group, labels, setting and age, and
//     no more.
//     Assumed: The real answer has more fields, such as a status, by
//     github.com/vitalyiegorov/tart-runner-fleet/issues/144. None says who made the set.
//   - Tells, of a set that is read by its number, what it has, also while it announces zero.
//     Measured: reading-at-zero.
//     Assumed: Measured for the assigned jobs alone, and that it shows none of those that wait.
//     That a list of sets, a new one and an update tell none is not measured.
//   - Drops the labels of a set on a server that does not take them, by DropsLabels.
//     Assumed: the README of github.com/actions/scaleset v0.5.0, on GitHub Enterprise Server.
//   - Gives back the jobs of a set that is deleted, and forgets its runners.
//     Assumed: The runners are read in github.com/vitalyiegorov/tart-runner-fleet/issues/144. What
//     becomes of the jobs, and of a runner that has one, is not measured.
//   - Ends empty the polls of a set that was deleted.
//     Assumed: Nobody has measured it.
//   - Gives a set the jobs whose labels it holds, in any order and case, where self-hosted is one
//     like any other and its own name is none.
//     Measured: TestObservationJobReachesScaleSetWithSupersetLabels, labels-choose-the-set,
//     one-word-at-two-levels, forms-of-a-label.
//   - Gives a job that names a runner group to the sets of that group alone.
//     Measured: group-and-label.
//     Assumed: Measured for the sets of an organization. Which jobs with a group reach one of a
//     repository, whose group is the default one, is not measured, and neither is that the case of
//     the name does not count, nor that a job waits for a group that is not there.
//   - Runs on machines of its own the jobs that ask for one of their labels alone, also when a set
//     holds it, by Hosted.
//     Measured: a-word-of-github.
//     Assumed: docs.github.com, Choosing the runner for a job, when no set holds the label. When
//     one does, it is measured for ubuntu-24.04 and a set of the repository. Who gets a job that
//     asks for another label or a group too is not measured, and neither is how soon such a machine
//     begins.
//   - Lets a list wait until a set holds it, and tells nobody before.
//     Measured: label-before-its-set, labels-choose-the-set, one-word-at-two-levels.
//     Assumed: Measured for half a minute. GitHub then takes up to 2.9 s to give the job to a new
//     set, and the simulator none.
//   - Shares the jobs of two sets by the room of each, and fills the first that was made, by
//     MostRoomFirst.
//     Measured: labels-choose-the-set.
//     Assumed: GitHub does so most of the time. Of 20 jobs that any of three sets of a repository
//     could have, each with room for all, 18 went to the first and 2 to the second. Whether it goes
//     by their age is not known. That another gets what the first has no room for fits four runs in
//     github.com/vitalyiegorov/tart-runner-fleet/issues/144.
//   - Gives a job to a set of its repository before one of its organization, whichever is older.
//     Measured: one-word-at-two-levels.
//     Assumed: Measured while both had room for every job. That the other gets what the first has
//     no room for, and which of an organization and its enterprise comes first, is not measured.
//   - Gives a set no more than it announced, and takes nothing back when it announces less.
//     Measured: 2026-08-11-advertised-capacity.md, number-is-kept, reading-at-zero.
//     Assumed: That nothing is taken back later than half a minute after the lower number, or once
//     a job of the set begins or ends, is not measured.
//   - Goes by the last number while the set has no session.
//     Assumed: Read in github.com/vitalyiegorov/tart-runner-fleet/issues/144, for a session that
//     was deleted.
//   - Gives a set of a group the jobs of the repositories that the group admits.
//     Measured: group-and-label.
//     Assumed: Measured for a repository that the group lists. That it keeps out the others, and
//     the public ones, is in docs.github.com, Managing access to self-hosted runners using groups.
//   - Gives a set of an enterprise the jobs of its organizations.
//     Assumed: docs.github.com, Managing access to self-hosted runners using groups. No suite
//     reaches an enterprise.
//   - Refuses a second session of a set.
//     Measured: TestASecondSessionIsRefusedRecognisably.
//   - Frees a set when its session has been silent for 50 s, by SessionLife.
//     Assumed: Seen once, by hand, in 2026-08-11-session-conflict.md, with no log and no test.
//   - Says at an opening how many jobs the set has, or none, by OpensAtZero.
//     Assumed: That it may say none while runners work is read in
//     github.com/actions/actions-runner-controller/issues/4756.
//   - Tells a session that was replaced nothing.
//     Assumed: Seen once in github.com/vitalyiegorov/tart-runner-fleet/issues/144.
//   - Refuses with a 400 what is asked of a session that is closed.
//     Assumed: Read in github.com/vitalyiegorov/tart-runner-fleet/issues/144, for an identity that
//     no session had.
//   - Ends the token of a queue an hour after it was given, by QueueTokenLife.
//     Assumed: Nobody has measured it.
//   - Holds a poll with nothing to tell for 50.3 s, by Hold.
//     Measured: TestNothingIsDeliveredAtZeroCapacity.
//   - Refuses a poll whose number, or whose last message, is no number.
//     Assumed: Nobody has measured it.
//   - Tells nothing to a set that announces zero.
//     Measured: TestNothingIsDeliveredAtZeroCapacity.
//     Assumed: That the start and the end of a job wait too is not measured.
//   - Delivers after a raise what waited, by RaiseDelivers.
//     Measured: TestAWaitingJobIsDeliveredAfterARaise, raise-delivers,
//     2026-12-24-a-raise-delivers-what-waited.md.
//     Assumed: GitHub takes up to 1.0 s for it, and the simulator none.
//   - Gives a message again, the same, until it is acknowledged.
//     Measured: TestDeliveryIdentityIsStable.
//   - Numbers the messages of each set from 100000001.
//     Measured: TestDeliveryIdentityIsStable.
//     Assumed: Measured for sets of a repository, and read in
//     github.com/vitalyiegorov/tart-runner-fleet/issues/144 that a new session goes on from them.
//   - Tells that a job started with the next poll, by Started.
//     Assumed: Read in github.com/actions/scaleset/issues/122. In the weekly contract it came
//     within 13 s of each start, with a poll in progress, and its log does not say what ended that
//     poll.
//   - Gives, with a message that ends a poll, those that waited before it.
//     Assumed: Nobody has measured it.
//   - Runs a job once, on one runner, and frees its place.
//     Measured: TestOrganizationJitAssignmentNotBound.
//     Assumed: When the place is free is not measured.
//   - Does not tell the end of a job that ran, by Completed.
//     Measured: 2026-08-11-repository-cache-scope.md.
//     Assumed: Six minutes were watched. That it comes later, and when, is not measured.
//   - Takes back after 300.4 s a job that no runner took, and tells the set that it was cancelled,
//     by Lapse.
//     Measured: TestLapsedAssignmentIsCancelledAndRequeued.
//   - Gives again half a second later, under another identity, a job that it took back, by Return.
//     Measured: TestLapsedAssignmentIsCancelledAndRequeued.
//     Assumed: Three runs of four saw it. In the other one the job had not come back after seven
//     and a half minutes, and what became of it is not known. With Returns 0 the set hears the same
//     cancellation, and the job ends and never comes back. A longer Return gives it back later.
//     What else may bring it back is not measured, and the simulator cannot be told of it.
//   - Ends a job that went back three times, by Returns.
//     Assumed: The three times are read in the README of github.com/actions/scaleset v0.5.0, which
//     also says that the delays grow. The end is not measured.
//   - Ends a job that waited a day, by QueueLimit.
//     Assumed: docs.github.com, Actions limits. That a return does not begin the day again is not
//     measured.
//   - Tells the set of a cancelled run whose job no runner has, as of one that is taken back.
//     Assumed: Nobody has measured it.
//   - Gives a runner the job that was assigned first, 8 s after its start, by Connect.
//     Measured: TestOrganizationJitAssignmentNotBound.
//     Assumed: The weekly contract saw 5.3 to 13.0 s from the start until the set was told.
//   - Registers a runner before it starts, and forgets it when it is asked to.
//     Measured: TestRepositoryScaleSetAndJitRunner, forms-of-a-label.
//     Assumed: Here it takes every name. The run 52203333676 of that question had one of 64
//     characters taken, and which ones GitHub refuses is not measured.
//   - Tells a set how many runners it has, and how many of them have a job or wait for one.
//     Assumed: The client gives the names of the numbers. What each one counts is not measured.
//   - Refuses a second runner of one name.
//     Assumed: The client knows the refusal by its name. When it is given is not measured.
//   - Refuses to remove a runner that has a job, or that it does not know.
//     Assumed: The client knows both refusals by their names.
//   - May remove a runner in the middle of its job, which goes on, by RemovesBusy.
//     Assumed: Read in github.com/actions/actions-runner-controller/issues/4756.
//   - Starts one runner with a configuration, and none once it is removed.
//     Assumed: Nobody has measured it.
//   - Fails after 10 minutes the job of a runner that went silent, and keeps a silent runner with
//     none, by Lost.
//     Assumed: Nobody has measured it.
