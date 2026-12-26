# Errors, guards and fallbacks

Before you call a guard or a default junk, find where the value comes from. From outside the program, a check is earned. Never drop a permission, path or origin check. Removing any of these can change behaviour: where it would, report it instead.

## swallowed-error
- Looks like: an empty `catch` or `except`, an error assigned to nothing, a handler that says nothing.
- Check: what happens to the user or the data when the call fails?
- Not junk when: best-effort cleanup or a cosmetic step whose failure changes nothing, ideally with a comment. If data is lost, it is a bug.

## empty-on-error
- Looks like: a failure comes back as an empty list, zero, null or "ok", so broken reads as empty or done; a stub with a confident name that answers success.
- Check: can the caller tell "nothing there" from "could not read"?
- Not junk when: the error is the expected "not there yet", or the contract says best effort. Changing it changes behaviour: report it.

## log-and-continue
- Looks like: logged and then carried on as if it had worked, or logged and also raised, so each level reports it again.
- Check: follow the next lines and the caller.
- Not junk when: nobody is there to take the error (a background loop, shutdown, one bad entry of a list) and the log is the handling.

## noise-error-wrap
- Looks like: a wrap or rethrow that adds no fact ("failed: ..."), `catch` that only throws again, "something went wrong" with the cause dropped.
- Check: read the final message a person would see.
- Not junk when: it says what was being tried, turns a low-level text into one a user can act on, changes the error's type, or the block also cleans up.

## error-text-matching
- Looks like: a branch chosen by the words of an error message.
- Check: does the source offer an error type, code or value?
- Not junk when: the text is all there is (another program's output, a remote service's message).

## impossible-guard
- Looks like: a check the type, the constructor, the router or the only caller has already made pointless; a "should never happen" branch; a null check on what is never null; a defensive copy of what nobody changes.
- Check: list every caller and every writer of the value.
- Not junk when: the value comes from outside, an empty value is a documented state, the guard also stops a write, or it fails loudly to catch a case added later.

## repeated-check
- Looks like: the same validation in two or three layers of one call path.
- Check: find every entry to the inner function.
- Not junk when: each layer can be entered on its own, the second check runs under a lock after things may have changed, or one path skips the first.

## silent-default
- Looks like: a fallback value (`x or "unknown"`, `?? ""`) where a missing value means something upstream broke; several spellings of one field tried in turn.
- Check: when can the value be missing, by the type or the data's source? Note that `||` and `or` also replace a real 0 or "" (a bug).
- Not junk when: the value is optional and this is the documented default.

## second-path-fallback
- Looks like: try the real way and, on failure, do a rougher or older way; two paths to keep, one rarely run.
- Check: search the docs, settings and tests for the second path.
- Not junk when: it is a stated feature, a test runs it, or it serves a platform or version the project supports. Report it only when none of those holds and you cannot name the case it serves.

## needless-retry
- Looks like: a retry or re-poll with no known passing failure; retries on top of retries.
- Check: name the failure that passes by itself.
- Not junk when: that failure exists (network, rate limit, a busy file, a service still starting), tries are bounded and the last error shows.

## sleep-for-order
- Looks like: a sleep or timer that waits for something else to finish; a test that sleeps and then asserts.
- Check: what event is it standing in for?
- Not junk when: a debounce, a rate limit, polling with a deadline, or a timeout that only fails a hung test. Where it hides a race, that is a bug.

## Sources
- [Go wiki: code review comments, handle errors](https://go.dev/wiki/CodeReviewComments)
- [Dave Cheney, Don't just check errors, handle them gracefully](https://dave.cheney.net/2016/04/27/dont-just-check-errors-handle-them-gracefully)
- [Alexis King, Parse, don't validate](https://lexi-lambda.github.io/blog/2019/11/05/parse-don-t-validate/)
- [AWS Builders' Library, Avoiding fallback in distributed systems](https://aws.amazon.com/builders-library/avoiding-fallback-in-distributed-systems/)
- [Martin Fowler, Eradicating non-determinism in tests](https://martinfowler.com/articles/nonDeterminism.html)
