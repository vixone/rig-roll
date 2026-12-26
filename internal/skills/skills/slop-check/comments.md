# Comments

A comment that says why, or names a race, a lock rule or a bug, stays. When such a comment also carries history, keep the reason and cut the history.

## restating-comment
- Looks like: says what the next line, the name or the signature already says; step labels; parameter lines that repeat the parameter names.
- Check: cover the comment and read the code. Did you lose a fact?
- Not junk when: it adds a why, a unit, what an empty value means, which errors come back, who holds a lock; a one-line doc the language's tooling asks for that adds a fact; a short guide line that spares reading a long block.

## history-comment
- Looks like: tells the change instead of the code: "now", "no longer", "used to", "removed the old helper", "as requested", a task or ticket number given as the whole reason.
- Check: would a reader who never saw the old code gain anything? `git log` already holds the change.
- Not junk when: "no longer" is about run time; the past is why the code is so ("this used to deadlock"); old data it speaks of still exists; it links a document that is there and gives the reason.

## essay-comment
- Looks like: far longer than what it heads; paragraphs added by each later change; a doc comment that retells private steps.
- Check: strike each sentence that the code or the signature already gives.
- Not junk when: every paragraph still holds: a contract the signature cannot show, a cost or an order a caller must know, a protocol note. When in doubt, keep it: a lost warning costs more.

## wrong-comment
- Looks like: false about the code beside it: a name, file or flag that is gone, a number, order or rule the code does not follow.
- Check: search each name it mentions; compare each figure with the code.
- Not junk when: never. Correct or move it rather than lose what it meant to say. If the code is the wrong side, that is a bug.

## leftover-comment
- Looks like: commented-out code; "rest of the code here"; "in a real app you would"; a TODO that names no task; "for now", "should work".
- Check: does anything say when or why it would come back?
- Not junk when: an example in a doc comment; a known limit with what would lift it; a workaround for a named outside bug.

## banner-comment
- Looks like: rows of `=` or `-` around a title; `// end if`; a title that only repeats the names below it.
- Check: does it help anyone find their place?
- Not junk when: it is the way to find parts in one very long file, the project does it everywhere, or a tool reads it as a marker.

## model-voice
- Looks like: chat talk and inflated words in code, names and screen text: "I've added", "seamlessly", "robust", "leverage", "comprehensive", "feel free".
- Check: search those words, then read each hit.
- Not junk when: it is the project's own term, has an exact technical sense, or is data (a list of words to avoid, a prompt the code sends and you have judged apart).

## emoji-decoration
- Looks like: emoji and ornament as markers in logs, comments, headings and lists.
- Check: does the mark carry anything the words do not?
- Not junk when: it is data, a test input, a user's own choice, or part of an agreed design or house style.

## Sources
- [antirez, Writing system software: code comments](https://antirez.com/news/124)
- [Go doc comments](https://go.dev/doc/comment)
- [Wikipedia: Signs of AI writing](https://en.wikipedia.org/wiki/Wikipedia:Signs_of_AI_writing)
