// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const update = "internal/githubactions/update.go"

func init() { List = append(List, messages...) }

// messages is what would have a poll give another thing than what GitHub said, or ask it
// for more than there is room for.
var messages = []Fault{
	{
		Name: "a message that nobody can read is told without its id",
		File: update,
		Old:  "ours && e.message.ID != 0",
		New:  "ours && e.message.ID < 0",
		Test: "TestAMessageThatNobodyCanReadKeepsItsId/another_type",
	},
	{
		Name: "a message that breaks the client is told without its id",
		File: call,
		Old:  "		e.message, _ = c.last.message()",
		New:  "		_ = e.message",
		Test: "TestAMessageThatBreaksTheClientKeepsItsId",
	},
	{
		Name: "a bad number costs a message its id",
		File: update,
		Old:  "			if into(&numbers) && numbers.Assigned != nil && *numbers.Assigned >= 0 {",
		New:  "			if !into(&numbers) {\n				return Update{}, \"\"\n			}\n			if numbers.Assigned != nil {",
		Test: "TestAMessageThatNobodyCanReadKeepsItsId/a_bad_number",
	},
	{
		Name: "a message that was cut on its way is told as one that nobody can read",
		File: update,
		Old:  " || !a.came()",
		New:  "",
		Test: "TestAMessageWithNoIdIsAnError/a_cut_one",
	},
	{
		Name: "a message with no id is taken for one that can be handled",
		File: session,
		Old:  "msg.MessageID < 1",
		New:  "msg.MessageID < 0",
		Test: "TestAMessageWithNoIdIsAnError/no_id",
	},
	{
		Name: "a message that says no number is taken for one of no jobs",
		File: update,
		Old:  "Counted: seen.Counted}",
		New:  "Counted: msg.Statistics != nil}",
		Test: "TestAPollGivesNumbersAndRows/no_number_among_the_others",
	},
	{
		Name: "a number that came bad the second time is the first one",
		File: update,
		Old:  "			m.Assigned, m.Counted = 0, false\n",
		New:  "",
		Test: "TestAMessageThatNobodyCanReadKeepsItsId/a_number_that_is_bad_the_second_time",
	},
	{
		Name: "a part of an id is taken for an id",
		File: update,
		Old:  "err != nil || value.Kind() == '0' && in.InputOffset() == end",
		New:  "err != nil || in.InputOffset() > end",
		Test: "TestAMessageWithNoIdIsAnError/a_part_of_its_id",
	},
	{
		Name: "a name in another case is no name of GitHub",
		File: update,
		Old:  "strings.ToLower(token.String())",
		New:  "strings.Replace(token.String(), \"messageId\", \"messageid\", 1)",
		Test: "TestAMessageThatNobodyCanReadKeepsItsId/names_in_another_case",
	},
	{
		Name: "a poll that brings what has no id does not say so",
		File: call,
		Old:  "last.good() && last.place == queue",
		New:  "false",
		Test: "TestAMessageWithNoIdIsAnError/a_page",
	},
	{
		Name: "a room below zero is announced to GitHub",
		File: update,
		Old:  "	room = max(room, 0)\n	msg, seen, err := s.next(ctx, polling, room)\n",
		New:  "	msg, seen, err := s.next(ctx, polling, room)\n	room = max(room, 0)\n",
		Test: "TestOffersAreTakenUpToTheRoom",
	},
	{
		Name: "the history does not say how a job ended",
		File: update,
		Old:  "j.RunnerName, j.Result)",
		New:  "j.RunnerName, \"\")",
		Test: "TestAPollGivesNumbersAndRows/a_job_that_began_and_one_that_ended",
	},
	{
		Name: "a scale set asks for more jobs than it has room for",
		File: update,
		Old:  "min(len(offers), room)",
		New:  "len(offers)",
		Test: "TestOffersAreTakenUpToTheRoom",
	},
	{
		Name: "offers that are refused cost the number of their message",
		File: update,
		Old:  "		_, u.AcquireError = s.acquire(ctx, creating, offers)",
		New:  "		if _, err := s.acquire(ctx, creating, offers); err != nil {\n			return Update{}, err\n		}",
		Test: "TestAPollThatEndsWithItsOffersKeepsItsMessage",
	},
	{
		Name: "GitHub is told to forget another message than the one that was handled",
		File: session,
		Old:  "s.mc.DeleteMessage(ctx, int(id))",
		New:  "s.mc.DeleteMessage(ctx, int(id)+1)",
		Test: "TestAMessageIsNotAskedForAgain",
	},
	{
		Name: "a message that was handled is asked for again when GitHub does not forget it",
		File: session,
		Old:  "	s.lastID = assignment.SourceDeliveryID(id)",
		New:  "	_ = id",
		Test: "TestAMessageIsNotAskedForAgain",
	},
}
