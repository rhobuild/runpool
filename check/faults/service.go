// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

func init() { List = append(List, service...) }

// service is what would leave jobs waiting while the program says that it is
// well, or start more of them than the computer has room for.
var service = []Fault{
	{
		Name: "a session that is dead is never replaced",
		File: delivery,
		Old:  "if failures < receiveFailuresBeforeReopen || b.newSession == nil {",
		New:  "if true {",
		Test: "TestARepeatedlyFailingSessionIsReplaced",
	},
	{
		Name: "one failed poll ends the loop of its repository",
		File: delivery,
		Old: `			failures = s.discardSpentSession(ctx, b, failures)
			select {
			case <-time.After(s.backoff()):
			case <-ctx.Done():
				return
			}
			continue`,
		New:  `			return`,
		Test: "TestASessionThatRecoversIsNotReplaced",
	},
	{
		Name: "one failed start at GitHub ends the loop of its repository",
		File: delivery,
		Old: `				s.recordProviderFailure(ctx, b, err)
				select {
				case <-time.After(s.backoff()):
				case <-ctx.Done():
					return
				}
				continue
			}
		}

		// Local work`,
		New: `				s.recordProviderFailure(ctx, b, err)
				return
			}
		}

		// Local work`,
		Test: "TestAnUnreachableProviderDoesNotEndTheLoop",
	},
	{
		Name: "a binding that cannot keep what GitHub hands over reports that it is well",
		File: delivery,
		Old: `			// is a log line nobody is watching for.
			s.recordProviderFailure(ctx, b, err)
`,
		Test: "TestABindingThatCannotPersistWhatItIsHandedStopsReadingAsHealthy",
	},
	{
		Name: "a message that is not acknowledged is asked for again with no pause",
		File: delivery,
		Old:  "		if !advanced {",
		New:  "		if _ = advanced; false {",
		Test: "TestAMessageThatIsNotAcknowledgedIsAskedForWithAPause",
	},
	{
		Name: "a job waits for the next poll to start",
		File: delivery,
		Old: `		s.scheduler.schedule(ctx, b)

		if !advanced {`,
		New:  `		if !advanced {`,
		Test: "TestAJobStartsAsSoonAsItsMessageIsKept",
	},
	{
		Name: "how many jobs GitHub has for a binding is not counted",
		File: delivery,
		Old:  "			s.allocator.SetAssignedDemand(b.key, msg.Statistics.Assigned)\n",
		Test: "TestAJobStartsAsSoonAsItsMessageIsKept",
	},
	{
		Name: "a long queue ends at its first batch",
		File: scheduler,
		Old:  "		if len(ready) < batchSize {",
		New:  "		if true {",
		Test: "TestSchedulerDrainsSeveralBoundedBatches",
	},
	{
		Name: "a full disk does not stop a job from starting",
		File: scheduler,
		Old: `	if s.pressure().AdmissionClosed() {
		return
	}
`,
		Test: "TestAdmissionClosesUnderPressure",
	},
	{
		Name: "jobs start before the disk was measured",
		File: monitor,
		Old: `	m.level.Store(int32(disk.Unknown))
	m.gate.Hold(true)
	m.persist`,
		New: `	m.level.Store(int32(disk.Normal))
	m.persist`,
		Test: "TestANewMonitorClosesAdmissionUntilItMeasures",
	},
	{
		Name: "the disk is measured once and never again",
		File: monitor,
		Old:  "			m.pass(ctx)\n",
		Test: "TestTheDiskIsMeasuredAgain",
	},
	{
		Name: "jobs start on a disk that can be measured no more",
		File: monitor,
		Old: `			m.level.Store(int32(disk.Unknown))
			m.gate.Hold(true)
`,
		Test: "TestTheDiskIsMeasuredAgain",
	},
	{
		Name: "a disk that fills stops no job while the store does not answer",
		File: monitor,
		Old: `	if !requiresDurableOpen {
		m.apply(next)
	}
	if err := m.persist(ctx, prev, next, facts, ""); err != nil {`,
		New: `	if err := m.persist(ctx, prev, next, facts, ""); err == nil {
		m.apply(next)
	} else {`,
		Test: "TestClosingDoesNotDependOnPersistence",
	},
	{
		Name: "jobs start again on a verdict that was not kept",
		File: monitor,
		Old:  "	if !requiresDurableOpen {",
		New:  "	if true {",
		Test: "TestOpeningDependsOnPersistence",
	},
	{
		Name: "the network of the jobs is closed, and the end of the program hides it",
		File: monitor,
		Old:  "context.WithTimeout(context.WithoutCancel(ctx), sandboxRecordBudget)",
		New:  "context.WithTimeout(ctx, sandboxRecordBudget)",
		Test: "TestASandboxFailureIsRecordedWhileTheControllerIsStopping",
	},
	{
		Name: "the network of the jobs is closed, and the status document does not say so",
		File: "internal/command/statusdto.go",
		Old:  "		doc.Sandbox = &sandboxDTO{LastPassAt: rfc3339(sb.At), Error: sb.Error}",
		New:  "		doc.Sandbox = &sandboxDTO{LastPassAt: rfc3339(sb.At)}",
		Test: "TestTheDocumentSaysWhyTheGatewaysAreClosed",
	},
	{
		Name: "the second page of the jobs that wait for a person is the first one again",
		File: "internal/store/serving.go",
		Old: `	rows, err := t.q.ListManualReviewAttemptPage(t.ctx, sqlitedb.ListManualReviewAttemptPageParams{
		AfterReceivedAt: afterReceivedAt,
		AfterID:         afterID,`,
		New: `	_, _ = afterReceivedAt, afterID
	rows, err := t.q.ListManualReviewAttemptPage(t.ctx, sqlitedb.ListManualReviewAttemptPageParams{`,
		Test: "TestAttemptPagesUseStableFIFOKeysAndReportTheWholeQueue",
	},
	{
		Name: "a capsule that died does not say why",
		File: capsule,
		Old:  "	if len(said) == 0 {",
		New:  "	if true {",
		Test: "TestACapsuleThatDiedSaysWhy",
	},
}
