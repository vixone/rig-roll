# T-297: the brittle tests, their causes and what was done

"Test" or "rig-roll" says which was at fault. `F/` is `internal/factory`,
`W/` is `internal/web`, `H/` is `internal/hub`.

## The tests named in the request

| Test | Cause | At fault | Done |
|---|---|---|---|
| `TestAStageGoneDuringItsWait/check` | It waited for words that show for 4 to 12 ms on Linux; the wait helper looks every 20 ms. | Test | `ca7c454`: waits at the held verdict. `479fdcc`: the check ends when the test says, not after 2 s. |
| `TestARedSharedCheckGoesOneAtATime` | It waited for a step that lasts a few ms on Linux. | Test | `ca7c454`: a gate holds the Builder's turn. |
| `TestANoteWithAnEndLeavesWhenItsTaskIsMerged` | A Lead turn that started between the two ends took the first line. | Test | `ca7c454`: the test's team has idle loops. |
| `TestASnapshotLeavesOutAFolderThatIsItsOwnRepository` | It committed with the computer's git name, and a new computer has none. | Test | `58d671a`: the test names its own author. |
| `TestBuildsForEverySystem` | Compiling for every system with an empty cache took 21.7 s of 20 allowed. | Test limit | `58d671a`: CI compiles first. T-297: on GitHub a slow test is only named. |

## Failed in the first series (unfixed code, 10 runs, 6 red)

| Test | Runs | Cause | At fault | Done |
|---|---|---|---|---|
| `F/TestASessionOverTheLimitStartsFreshBeforeItsNextTurnAfterARestart/lead` | 3 | The Lead's words also reached the Builder's brief, at a time that varied. | Test | Looks at the member's own prompt. |
| `F/TestAMembersOwnNoteRestartsNoPi/builder` | 2 | A fresh start asked for as a turn ended was overtaken by the next message. | rig-roll | The fresh start comes first (`asked.go`). |
| `W/TestTheConversationRoutes` | 1 | The sweep at start removed what the test had just written. | Test | Waits for the sweep. |
| `W/TestStopOnAHeldMember` | 1 | A command was listed before it was at its gate, so the hold could come first. | Test | Waits for both. |
| `F/TestAStageStartsFreshInAnAlmostFullChat/above_the_line,_cache_run_out` | 1 | An older usage reading could overwrite a newer one. | rig-roll | Readings are kept in order (`member.go`). |

The one run on the fixed code failed `F/TestTheMembersNameStandsForTheCopyOnItsChat`:
it asked for a compaction before the turn had let go of its member (test;
`006d4b3`).

## Failed in a later run (after the review, on `afe08ff`)

| Test | Cause | At fault | Done |
|---|---|---|---|
| `F/TestALongStageGetsOneLookForEachStretch`, `F/TestNoAnswerOrAWrongFormGoesOn` | They read a second look from the Lead's queue, but the running Lead loop can take it first. | Test | `d1e0e98`: they read the Lead's prompt. |
| `W/TestFlowUsesTheSameCosts` | The sweep at start could take sessions written for tasks that are not there. | Test | `d1e0e98`: the test's team runs no sweep. |

The next run, on `40b2c52`, failed one test:

| Test | Cause | At fault | Done |
|---|---|---|---|
| `F/TestAnOldTeamAndStateLoadAndRun` | The sweep at start could take the saved session of a task that is not there. | Test | Its team starts with no sweep (`openUnswept`). |

That cause had now shown twice, so it was searched for: in a copy of the code
the sweep at start ran before `Open` returned, and then 300 ms late, over the
factory, web and hub packages. It found these, which save a session of T-1
before T-1 is there. They now start with no sweep too (test):
`F/TestAStageStartsFreshInAnAlmostFullChat`,
`F/TestABuildStageInAFullChatGetsItsBriefInAFreshOne` and
`F/TestEachMemberStartsFreshAtItsOwnNumberBeforeAStage`.

## Found by searching

### A turn had to still run while the test looked or acted (test)

Each had a fixed delay. Now a gate holds the turn until the test lets it go.

- `F/asking_test.go`: all the tests of a stage's question
  (`TestAStageWaitsForItsQuestionsAnswer` and the others in the file)
- `F/`: `TestTheBacklogTurnAndARebuild`, `TestConversationsQueue`,
  `TestTwoQueuedTurnsArriveOneByOne`, `TestFreshStartBetweenLeadTurns`,
  `TestOwnerMessageGoesAheadOfTaskTurns`, `TestStoppingATaskDropsItsLeadTurns`,
  `TestTwoTasksEachGetTheirOwnRouteChoice`, `TestRetroNowAndTheSetting`,
  `TestTheRetroWaitsBehindEverythingElse`, `TestMessageReplyIsNotTheHandover`,
  `TestAStagePastTheLimitGoesOnInAFreshSession`, `TestALateLeadAnswerIsDropped`,
  `TestAStageQuestionOfATeamOfOneNamesNoOneElse`,
  `TestMovingAWaitingTaskToTheFrontMakesItStartNext`,
  `TestWithTwoBuildersTheOrderPicksWhatStarts`,
  `TestFreshStartOfAMemberAtWorkIsAskedFor`
- `F/`, scaling and side by side: `TestACopyInAStageIsNeverStopped`,
  `TestTheSlowDownPointHoldsANewCopy`,
  `TestTwoQueuedTasksBringUpASecondBuilderThatStopsWhenIdle`,
  `TestATryAgainStaysWithTheTasksBuilder`, `TestClosingAWaitingTaskLetsGoOfItsPlace`,
  `TestOneBuilderTakesTasksOneAfterAnother`, `TestTwoBuildersBuildTwoTasksAtOnce`,
  `TestWithoutGitTasksRunOneAfterAnother`, `TestABuilder2SeatBesideBuilderCopies`,
  `TestAtBuildersHighestTheSecondTaskWaitsAndSaysWhy`,
  `TestAHeldTaskAndTheTopBarSayTheSame`, `TestThePillNamesEachRunningTask`,
  `TestSwitchingScalingOffAndOn`, `TestTheSignSaysHeldByTheCap`,
  `TestACopyCannotMessageItself`, `TestRaisingTheLimitStartsWaitingTasks`,
  `TestATaskParkedForARebuildGoesOnAfterTheRestart`
- `F/`, after the review: `TestAddingASkillCutsNoTurn`,
  `TestOwnerAnsweringFirstBeatsTheLead`, `TestARebuildWaitsForANoteUnderWay`,
  `TestATurnDuringTheNoteRunsOnTheFreshSession`, `TestBusyNamesWhoIsWorking`,
  `TestTheReviewAgainKeepsItsNotes`,
  `TestTheReviewStartsBeforeTheCheckAndItsVerdictWaits`,
  `TestAVerdictAfterThePassedCheckGoesOn`,
  `TestEachMemberStartsFreshAtItsOwnNumberInTheMiddleOfAStage`,
  `TestAClashBeforeTheReviewGoesBackToTheBuilder`, `TestNoClashWhenOtherFilesChanged`,
  `TestTheFirstBriefHasTheEditedRequest`,
  `TestOwnWordsOnAMergeCardGoBackToTheTeamNow`,
  `TestOwnWordsOnAMergeCardSendTheTaskBackAtOnce`, `TestANoteAddedMeanwhileStays`,
  the three `TestS6...` tests of `behind_test.go` that use `clashRun`, and the
  tests of a recheck that use `cardOnList`
- `H/`: `TestOnlyTheFactoryOnRigRollsCheckoutCanRebuild`,
  `TestHandedTaskComesBackToOneMergeCard`, `TestHandedTaskClashesAsAnyBranch`,
  `TestHandedTaskSurvivesARestart`
- `W/`: `TestTheLeadStopsAWorkingCopyOnlyWithAnyway`,
  `TestTheHubStreamSaysWhenALeadsRebuildMovesOn`,
  `TestARebuildTheLeadSetIsLeftAlone`,
  `TestAWorkingTeamGetsOneSelfUpdateInHalfAnHour`,
  `TestTheSignCountsOnlyCardsOnTheOwner`, `TestNeedsPassThroughTheToolsAndTheRoute`,
  `TestTaskEditForTheLeadAndTheOwner`,
  `TestAnAskedRecheckSendsAClashBackWithTheTriesUsedUp`, the tests of
  `board_test.go` that use `planningTask`
- `internal/pirun`: `TestSteerAndAbort`

### Other causes

| Tests | Cause | At fault | Done |
|---|---|---|---|
| `TestStopAGoalAndContinueIt` and every gate with several turns | macOS lets two removes of one file both succeed, so one `Next` let two turns go on. | Test tool | The fake Pi claims the gate by renaming it. |
| `F/TestAtTheCapTheGoalsReviewWaits`, `F/TestATaskHeldByScalingOffSaysWhy` | A fixed sleep before the state was there. | Test | Waits for the state. |
| `W/` restart tests (`restartwait_test.go`) | A command listed before it was at its gate. | Test | Waits for both. |
| `W/` rebuild tests (`rebuild_test.go`, `appmark_test.go`) | The hub is busy before the member works. | Test | Waits for the member at work. |
| `W/TestStatsOnThePhoneAreTheAnalyticsPagesFigures`, `W/TestTidyByRouteAndTool` | The sweep at start took what the test had written. | Test | Waits for the sweep. |
| `W/TestWrongKeysAreSlowedAndTheRightOneIsNot` | A 500 ms clock limit. | Test | Checks which answer comes first. |
| Slot order (`pitest/shards_test.go`) | A 150 ms sleep to get into the line. | Test | Waits until it is in the line. |
| `F/TestAStaleLockIsTakenOverAndLogged`, `W/TestATestOfAServerNamesThePartThatFailedAndSavesNothing` | A port that was free when looked at. | Test | A port that refuses (below 1024). |
| `internal/sshlink` tests | The same, for the test's SSH server. | Test | The test holds the port itself (`sshd -i`). |

## Delays and waits left in place

- Delays of 60 s or more: the turn is meant never to end within a test.
- `F/idle_test.go` (`TestALeadTurnOverTheLimitStartsFreshInIdleTime`),
  `F/leadq_test.go`, `F/midstage_test.go`, the Builder's in
  `F/memberfresh_test.go`: they only make turns overlap or check that nothing
  happens. A slow computer can make them pass by luck, not fail.
- The delays in `F/restart_test.go` (the review), `F/roles_test.go` and the
  `slowBuild` calls: what the test waits for stays once it is there, and where a
  review must not end early it has a gate.
- The 700 ms sleep in `F/side_test.go`: a slower computer only waits longer,
  which the check allows.
- Sleeps before "nothing happened" (in `awake`, `awakephone` and others) and
  the one before the kill in `internal/store`: a slow computer can only make
  them check less, not fail.
- The `Once` rules of the stop tests, values set by hand on a resting team and
  the port range of `mockports`: searched and left; none has failed.
- `F/mockidle_test.go` tests an idle time with real time: a use has to come 0.5
  to 1 s before the mock's time is up, so a stall that long would fail it. It
  has not failed; a cure needs a clock in rig-roll that the test drives.

## Known and not fixed

rig-roll: a member's turn asks for a fresh start; the turn ends but has not yet
let go of its member; a message for that member arrives now; it can be sent
before the fresh start, so it runs on the old session.
