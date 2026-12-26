# Layers, state and leftovers

## pass-through
- Looks like: a function, method or class that only hands the same arguments on; a "manager" or "service" that decides nothing.
- Check: does it change arguments, errors, types or timing?
- Not junk when: it does any of those, holds state, satisfies an interface, or is the public door of a module.

## single-use-name
- Looks like: a one-use helper, constant or type that hides nothing; a tiny file or folder for a few lines.
- Check: read it in place of the call. Is it clearer or worse?
- Not junk when: the name explains a hard step or gives a number its meaning, it splits a long function, a test calls it, or a framework fixes its place. One caller alone is no reason.

## needless-interface
- Looks like: an interface or abstract base with one implementation; a generic used with one type; an untyped map or `any` for a known shape; getters and setters that only get and set.
- Check: count implementers and users, test fakes included.
- Not junk when: a test fakes an outside service through it, a caller outside implements it, it breaks an import cycle, or the data is open at an outside boundary.

## mirrored-shapes
- Looks like: two types with the same fields and code that copies one into the other.
- Check: do they ever change apart?
- Not junk when: one is a wire or saved format and the other internal, one hides fields, or sharing would make modules depend the wrong way.

## derived-state
- Looks like: a value stored beside the one it follows from and updated by hand; several booleans for one state.
- Check: find every writer; can they disagree?
- Not junk when: it is a cache with one writer and a real cost to compute, or a snapshot taken on purpose.

## flag-argument
- Looks like: a boolean or mode parameter that picks between two bodies; calls like `f(x, true, false)`.
- Check: how much do the two paths share?
- Not junk when: the caller passes on a value it received, or the paths share almost everything.

## needless-concurrency
- Looks like: a thread, task or async call that is waited for at once; a lock round a value one thread owns; a cancel handle passed and never used.
- Check: what runs at the same time? Run a race detector where there is one.
- Not junk when: work runs side by side or outlives the request, a timeout waits, an interface asks for it, or a comment names the race.

## debug-output
- Looks like: plain debugging leftovers: a print of "here" or of a dumped variable, `console.log` of an object, a `debugger` or breakpoint line.
- Check: who would read this line?
- Not junk when: a person or a program reads it: command output, a log of a failure or of a decision, output behind a debug switch, a test message shown when the test fails.

## Sources
- [Go wiki: code review comments, interfaces](https://go.dev/wiki/CodeReviewComments#interfaces)
- [Martin Fowler, Flag argument](https://martinfowler.com/bliki/FlagArgument.html)
- [React: choosing the state structure](https://react.dev/learn/choosing-the-state-structure)
