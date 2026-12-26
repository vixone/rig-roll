# Tests

A test is junk when removing it loses no guard. Never drop an assertion by merging, and never delete the only test of a bug, a race or a safety rule. A slow test, or several assertions in one test, is no finding.

## test-cannot-fail
- Looks like: no assertion; a value compared with itself; an assertion inside a loop or branch that never runs; only "not null" where the value is known; the expected value made by the code under test.
- Check: break the code in a throwaway copy and run the test.
- Not junk when: the claim is "does not crash or hang" and the name says so, or two calls must agree.

## test-mirrors-code
- Looks like: the expected value worked out with the code's own formula; a constant restated; the order of internal calls asserted instead of the result.
- Check: would a correct rewrite of the code break it?
- Not junk when: the value or order is fixed from outside (a protocol, a saved format, a stated requirement).

## test-of-fake
- Looks like: it passes because the mock was told so; it tests the language or a library.
- Check: which line of the project's code could make it fail?
- Not junk when: what reaches the fake is output of the code under test, or the real thing is slow, costly or remote.

## source-text-test
- Looks like: reads a source file, page or document and searches it for strings instead of running behaviour.
- Check: can the behaviour be run instead?
- Not junk when: the rule is about the source itself: a banned call, a safety rule, two copies that must match.

## pinned-wording-test
- Looks like: fails when a message is reworded or harmless bytes change; large golden files compared whole.
- Check: what would a user or program lose if the text changed?
- Not junk when: the text is a contract: a code another program parses, a file format, words someone decided on. Often the fix is to assert less, not to delete.

## duplicate-test
- Looks like: two tests or table rows that go through the same branches with other values.
- Check: name the test that stays and what it covers; equal line coverage alone proves nothing.
- Not junk when: each pins another bug or edge, or the second run follows a change of state.

## copied-test-setup
- Looks like: the same opening lines in many tests; a test helper written twice, or one the test library already has.
- Check: what differs between the copies?
- Not junk when: the lines show what this test is about, or sharing would tie packages together for a few lines.

## obsolete-test
- Looks like: skipped or commented-out tests; tests of behaviour that is gone; checks that a removed thing stays absent.
- Check: does the thing still exist? Why is it skipped?
- Not junk when: the skip names a missing tool or platform and it runs elsewhere, or absence is a standing rule (a secret never logged).

## Sources
- [Google Testing Blog, Change-detector tests considered harmful](https://testing.googleblog.com/2015/01/testing-on-toilet-change-detector-tests.html)
- [Martin Fowler, Assertion free testing](https://www.martinfowler.com/bliki/AssertionFreeTesting.html)
- [Software Engineering at Google, unit testing](https://abseil.io/resources/swe-book/html/ch12.html)
- [testsmells.org, examples of test smells](https://testsmells.org/pages/testsmellexamples.html)
