// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

// mark says what one behaviour of the simulator rests on. It has at least one
// of measured and assumed, and both when only a part was measured.
type mark struct {
	// does is what GitHub does.
	does string
	// fields are those of Behavior that change it.
	fields []string
	// shown is the test of this package that shows it.
	shown string
	// measured names what saw the real GitHub do it: a test or a question of
	// test/contract/githubactions, or a record of docs/adr.
	measured []string
	// assumed is where the rest comes from, and what nobody has seen.
	assumed string
}

// What the assumptions rest on, each a page that anybody can read.
const (
	startIssue    = "github.com/actions/scaleset/issues/122"
	openingIssue  = "github.com/actions/actions-runner-controller/issues/4756"
	sharedSets    = "github.com/vitalyiegorov/tart-runner-fleet/issues/144"
	clientReadme  = "the README of github.com/actions/scaleset v0.5.0"
	groupsPage    = "docs.github.com, Managing access to self-hosted runners using groups"
	groupsCalls   = "docs.github.com, REST API endpoints for self-hosted runner groups"
	runnersCalls  = "docs.github.com, REST API endpoints for self-hosted runners"
	placesCalls   = "docs.github.com, REST API endpoints for repositories and for organizations"
	namesPages    = "docs.github.com, Renaming a repository and Renaming an organization"
	choosingPage  = "docs.github.com, Choosing the runner for a job"
	listsPage     = "docs.github.com, Using pagination in the REST API"
	appsPage      = "docs.github.com, Generating a JSON Web Token for a GitHub App"
	nobodyMeasure = "Nobody has measured it."
)

// marks has every behaviour. A test binds it to the fields of Behavior and to the
// tests that show each one, so none is without its mark. A behaviour that is
// measured later changes its mark in the same change.
var marks = []mark{
	{does: "refuses a credential that it did not give", shown: "TestAWrongTokenIsRefused",
		measured: []string{"TestInvalidCredentialFailsClosed"}},
	{does: "accepts a secret for its own use and address alone", shown: "TestASecretServesForItsOwnUse",
		assumed: nobodyMeasure},
	{does: "knows an App by the key that signs for it, for ten minutes at the most", shown: "TestAnAppIsKnownByItsKey",
		assumed: appsPage + ". Each question signs in as an App with its key. What GitHub does with another key, or with a longer " +
			"time, is not measured."},
	{does: "gives an App no secret for an account where it is not installed", shown: "TestAnAppServesItsOwnAccount",
		assumed: nobodyMeasure},
	{does: "ends the token of the service an hour after it was given", fields: []string{"TenantLife"},
		shown: "TestTheTokenOfTheServiceEnds", assumed: nobodyMeasure},
	{does: "refuses with a 401 a token of the service that ended before its time",
		shown: "TestATokenOfTheServiceMayEndBeforeItsTime", assumed: nobodyMeasure},

	{does: "gives a repository and an organization a number that is no other's, and says whether a repository is public",
		shown: "TestAnAddressHasItsNumber", assumed: placesCalls + "."},
	{does: "keeps that number, and all that the address has, under a new name", shown: "TestARenameKeepsTheNumber",
		assumed: namesPages + ", for the former names, and " + placesCalls + ", where a repository answers that it moved. That the sets, " +
			"their runners and the secrets that were given go along, and that a client registers by a former name, is not measured."},
	{does: "tells of an address to a person and to an App that is installed there", shown: "TestAnAddressIsReadByWhomItLetsIn",
		assumed: "Here an App has every permission. Which ones each call takes is in " + groupsCalls + ", and nobody has measured it."},
	{does: "tells of each group of an address whether it is open to all, and to public repositories, and lists those that were chosen",
		shown:    "TestAGroupTellsWhomItAdmits",
		measured: []string{"group-and-label"},
		assumed: "Measured for the list of those that were chosen, and that the number of a group is the one that the Actions service gives. " +
			"The rest is in " + groupsCalls + ", but for the list of a group that is open to all: that it is empty is not measured."},
	{does: "tells of each runner of an address whether it is online and whether it has a job", shown: "TestARunnerIsOnlineWhileItServes",
		assumed: runnersCalls + ". When a runner that is silent goes offline is not measured, and neither is whether its number " +
			"is the one that the Actions service gives: here it is another."},
	{does: "gives a list in pages of 30, or of up to 100 when it is asked to, with how many things there are in all", shown: "TestAListComesInPages",
		assumed: listsPage + ". The 30 and the count are in " + groupsCalls + ", and in those for self-hosted runners."},

	{does: "numbers the sets of each address from the first", shown: "TestNumbersRepeatBetweenAddresses",
		assumed: "The logs of the weekly contract show other numbers at each address. That a new repository begins at 1 is read in " + sharedSets + "."},
	{does: "finds the default group in any case", shown: "TestTheDefaultGroupIsFoundInAnyCase",
		measured: []string{"TestOrganizationDefaultGroupScaleSet"},
		assumed:  "It is asked for in lower case alone. The case of another group is not measured."},
	{does: "makes the name of a set its label when it is given none", shown: "TestASetWithNoLabelAnswersToItsName",
		measured: []string{"TestScaleSetSystemLabel"},
		assumed:  "The client sends the name as the label of a set that has none, so what GitHub does by itself is not measured."},
	{does: "keeps the labels that a set is given, without its name", shown: "TestLabelsComeBackWithoutTheName",
		measured: []string{"TestObservationCustomLabelsAreReturnedWithoutName", "forms-of-a-label"},
		assumed: "Here it takes every word, and any number of them. Measured for capitals, a dot, an underscore, 64 characters, self-hosted, " +
			"ARM64 and 20 labels on one set, but not whether the capitals come back. Which words GitHub refuses is not measured."},
	{does: "refuses with a 400 a set whose name has more than 64 characters", shown: "TestALongNameIsRefused",
		measured: []string{"forms-of-a-label"},
		assumed: "The run 52209257889 of that question looked for the longest one, among names of small letters, digits, dots and a hyphen. " +
			"GitHub's refusal there says that a name has 64 characters or less and none of \", /, :, <, >, \\, |, * and ?. Here it takes these too. " +
			"What GitHub does with one of them, and whether it counts characters or their bytes, is not measured. The words of the refusal are the simulator's own."},
	{does: "accepts an update of the labels and changes none", shown: "TestAnUpdateLeavesTheLabels",
		measured: []string{"TestObservationScaleSetLabelsAreFixedAtCreation"}},
	{does: "lets an update forbid a runner to update itself", shown: "TestTheProductAdoptsASet",
		measured: []string{"TestAnAdoptedScaleSetForbidsRunnerSelfUpdate"}},
	{does: "refuses a second set of one name in a group, and not of one label", shown: "TestNamesAreUniqueInAGroupAndLabelsAreNot",
		measured: []string{"TestObservationScaleSetsMayShareALabel"},
		assumed:  "The refusal of the name is read in " + sharedSets + ". That another group may have it is not measured."},
	{does: "tells of a set that is made, listed or updated its name, group, labels, setting and age, and no more", shown: "TestASetTellsNoMore",
		assumed: "The real answer has more fields, such as a status, by " + sharedSets + ". None says who made the set."},
	{does: "tells, of a set that is read by its number, what it has, also while it announces zero", shown: "TestAReadingTellsWhatASetHas",
		measured: []string{"reading-at-zero"},
		assumed: "Measured for the assigned jobs alone, and that it shows none of those that wait. That a list of sets, a new one " +
			"and an update tell none is not measured."},
	{does: "drops the labels of a set on a server that does not take them", fields: []string{"DropsLabels"},
		shown: "TestAServerMayDropTheLabels", assumed: clientReadme + ", on GitHub Enterprise Server."},
	{does: "gives back the jobs of a set that is deleted, and forgets its runners", shown: "TestADeletedSetGivesItsJobsBack",
		assumed: "The runners are read in " + sharedSets + ". What becomes of the jobs, and of a runner that has one, is not measured."},
	{does: "ends empty the polls of a set that was deleted", shown: "TestADeletedSetHearsNothing",
		assumed: nobodyMeasure},

	{does: "gives a set the jobs whose labels it holds, in any order and case, where self-hosted is one like any other and its own name is none",
		shown: "TestASetServesAJobWhoseLabelsItHolds", measured: []string{"TestObservationJobReachesScaleSetWithSupersetLabels",
			"labels-choose-the-set", "one-word-at-two-levels", "forms-of-a-label"}},
	{does: "gives a job that names a runner group to the sets of that group alone", shown: "TestAJobMayNameAGroup",
		measured: []string{"group-and-label"},
		assumed: "Measured for the sets of an organization. Which jobs with a group reach one of a repository, whose group is the default one, " +
			"is not measured, and neither is that the case of the name does not count, nor that a job waits for a group that is not there."},
	{does: "runs on machines of its own the jobs that ask for one of their labels alone, also when a set holds it", fields: []string{"Hosted"},
		shown: "TestAWordOfGitHubGoesToItsOwnMachines", measured: []string{"a-word-of-github"},
		assumed: choosingPage + ", when no set holds the label. When one does, it is measured for ubuntu-24.04 and a set of the repository. " +
			"Who gets a job that asks for another label or a group too is not measured, and neither is how soon such a machine begins."},
	{does: "lets a list wait until a set holds it, and tells nobody before", shown: "TestAListThatNoSetHoldsWaits",
		measured: []string{"label-before-its-set", "labels-choose-the-set", "one-word-at-two-levels"},
		assumed:  "Measured for half a minute. GitHub then takes up to 2.9 s to give the job to a new set, and the simulator none."},
	{does: "shares the jobs of two sets by the room of each, and fills the first that was made", fields: []string{"MostRoomFirst"},
		shown: "TestTwoSetsShareByTheirRoom", measured: []string{"labels-choose-the-set"},
		assumed: "GitHub does so most of the time. Of 20 jobs that any of three sets of a repository could have, each with room for all, 18 went to " +
			"the first and 2 to the second. Whether it goes by their age is not known. That another gets what the first has no room for fits four runs in " + sharedSets + "."},
	{does: "gives a job to a set of its repository before one of its organization, whichever is older", shown: "TestASetOfTheRepositoryComesFirst",
		measured: []string{"one-word-at-two-levels"},
		assumed: "Measured while both had room for every job. That the other gets what the first has no room for, and which of an organization " +
			"and its enterprise comes first, is not measured."},
	{does: "gives a set no more than it announced, and takes nothing back when it announces less", shown: "TestTheLastNumberIsTheRoom",
		measured: []string{"2026-08-11-advertised-capacity.md", "number-is-kept", "reading-at-zero"},
		assumed:  "That nothing is taken back later than half a minute after the lower number, or once a job of the set begins or ends, is not measured."},
	{does: "goes by the last number while the set has no session", shown: "TestTheNumberStaysWithNoSession",
		assumed: "Read in " + sharedSets + ", for a session that was deleted."},
	{does: "gives a set of a group the jobs of the repositories that the group admits", shown: "TestAGroupAdmitsRepositories",
		measured: []string{"group-and-label"},
		assumed:  "Measured for a repository that the group lists. That it keeps out the others, and the public ones, is in " + groupsPage + "."},
	{does: "gives a set of an enterprise the jobs of its organizations", shown: "TestAnEnterpriseServesItsOrganizations",
		assumed: groupsPage + ". No suite reaches an enterprise."},

	{does: "refuses a second session of a set", shown: "TestASecondSessionIsRefused",
		measured: []string{"TestASecondSessionIsRefusedRecognisably"}},
	{does: "frees a set when its session has been silent for 50 s", fields: []string{"SessionLife"}, shown: "TestADeadSessionIsFreed",
		assumed: "Seen once, by hand, in 2026-08-11-session-conflict.md, with no log and no test."},
	{does: "says at an opening how many jobs the set has, or none", fields: []string{"OpensAtZero"}, shown: "TestAnOpeningTellsTheNumber",
		assumed: "That it may say none while runners work is read in " + openingIssue + "."},
	{does: "tells a session that was replaced nothing", shown: "TestAReplacedSessionHearsNothing",
		assumed: "Seen once in " + sharedSets + "."},
	{does: "refuses with a 400 what is asked of a session that is closed", shown: "TestAClosedSessionIsNotValid",
		assumed: "Read in " + sharedSets + ", for an identity that no session had."},
	{does: "ends the token of a queue an hour after it was given", fields: []string{"QueueTokenLife"}, shown: "TestTheTokenOfTheQueueIsRenewed",
		assumed: nobodyMeasure},

	{does: "holds a poll with nothing to tell for 50.3 s", fields: []string{"Hold"}, shown: "TestAPollWithNothingToTellIsHeld",
		measured: []string{"TestNothingIsDeliveredAtZeroCapacity"}},
	{does: "refuses a poll whose number, or whose last message, is no number", shown: "TestAPollGivesItsNumbers",
		assumed: nobodyMeasure},
	{does: "tells nothing to a set that announces zero", shown: "TestZeroHearsNothing",
		measured: []string{"TestNothingIsDeliveredAtZeroCapacity"},
		assumed:  "That the start and the end of a job wait too is not measured."},
	{does: "delivers after a raise what waited", fields: []string{"RaiseDelivers"}, shown: "TestARaiseDeliversWhatWaited",
		measured: []string{"TestAWaitingJobIsDeliveredAfterARaise", "raise-delivers", "2026-12-24-a-raise-delivers-what-waited.md"},
		assumed:  "GitHub takes up to 1.0 s for it, and the simulator none."},
	{does: "gives a message again, the same, until it is acknowledged", shown: "TestAMessageComesUntilItIsAcknowledged",
		measured: []string{"TestDeliveryIdentityIsStable"}},
	{does: "numbers the messages of each set from 100000001", shown: "TestMessagesAreNumberedInEachSet",
		measured: []string{"TestDeliveryIdentityIsStable"},
		assumed:  "Measured for sets of a repository, and read in " + sharedSets + " that a new session goes on from them."},
	{does: "tells that a job started with the next poll", fields: []string{"Started"}, shown: "TestAStartIsTold",
		assumed: "Read in " + startIssue + ". In the weekly contract it came within 13 s of each start, with a poll " +
			"in progress, and its log does not say what ended that poll."},
	{does: "gives, with a message that ends a poll, those that waited before it", shown: "TestAMessageThatWaitsKeepsItsPlace",
		assumed: nobodyMeasure},

	{does: "runs a job once, on one runner, and frees its place", shown: "TestAJobRunsToItsEnd",
		measured: []string{"TestOrganizationJitAssignmentNotBound"},
		assumed:  "When the place is free is not measured."},
	{does: "does not tell the end of a job that ran", fields: []string{"Completed"}, shown: "TestAnEndMayNotBeTold",
		measured: []string{"2026-08-11-repository-cache-scope.md"},
		assumed:  "Six minutes were watched. That it comes later, and when, is not measured."},
	{does: "takes back after 300.4 s a job that no runner took, and tells the set that it was cancelled", fields: []string{"Lapse"},
		shown: "TestAJobThatIsNotTakenGoesBack", measured: []string{"TestLapsedAssignmentIsCancelledAndRequeued"}},
	{does: "gives again half a second later, under another identity, a job that it took back", fields: []string{"Return"},
		shown: "TestAJobThatWentBackIsGivenAgain", measured: []string{"TestLapsedAssignmentIsCancelledAndRequeued"},
		assumed: "Three runs of four saw it. In the other one the job had not come back after seven and a half minutes, and what became of it " +
			"is not known. With Returns 0 the set hears the same cancellation, and the job ends and never comes back. A longer Return gives it " +
			"back later. What else may bring it back is not measured, and the simulator cannot be told of it."},
	{does: "ends a job that went back three times", fields: []string{"Returns"}, shown: "TestAJobThatGoesBackTooOftenEnds",
		assumed: "The three times are read in " + clientReadme + ", which also says that the delays grow. The end is not measured."},
	{does: "ends a job that waited a day", fields: []string{"QueueLimit"}, shown: "TestAJobWaitsNoLongerThanADay",
		assumed: "docs.github.com, Actions limits. That a return does not begin the day again is not measured."},
	{does: "tells the set of a cancelled run whose job no runner has, as of one that is taken back", shown: "TestACancelledRun",
		assumed: nobodyMeasure},

	{does: "gives a runner the job that was assigned first, 8 s after its start", fields: []string{"Connect"},
		shown:    "TestARunnerTakesTheJobThatWasAssignedFirst",
		measured: []string{"TestOrganizationJitAssignmentNotBound"},
		assumed:  "The weekly contract saw 5.3 to 13.0 s from the start until the set was told."},
	{does: "registers a runner before it starts, and forgets it when it is asked to", shown: "TestARunnerIsRegisteredBeforeItStarts",
		measured: []string{"TestRepositoryScaleSetAndJitRunner", "forms-of-a-label"},
		assumed: "Here it takes every name. The run 52203333676 of that question had one of 64 characters taken, and which ones GitHub refuses " +
			"is not measured."},
	{does: "tells a set how many runners it has, and how many of them have a job or wait for one", shown: "TestASetIsToldOfItsRunners",
		assumed: "The client gives the names of the numbers. What each one counts is not measured."},
	{does: "refuses a second runner of one name", shown: "TestTwoRunnersOfOneName",
		assumed: "The client knows the refusal by its name. When it is given is not measured."},
	{does: "refuses to remove a runner that has a job, or that it does not know", shown: "TestARunnerIsRemovedUnlessItHasAJob",
		assumed: "The client knows both refusals by their names."},
	{does: "may remove a runner in the middle of its job, which goes on", fields: []string{"RemovesBusy"},
		shown: "TestARunnerMayBeRemovedInTheMiddleOfItsJob", assumed: "Read in " + openingIssue + "."},
	{does: "starts one runner with a configuration, and none once it is removed", shown: "TestAConfigurationStartsOneRunner",
		assumed: nobodyMeasure},
	{does: "fails after 10 minutes the job of a runner that went silent, and keeps a silent runner with none", fields: []string{"Lost"},
		shown: "TestARunnerThatIsStoppedSaysNothing", assumed: nobodyMeasure},
}
