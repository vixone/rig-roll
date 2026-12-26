# Documents and files

A decision record, an approved design, a changelog and a dated snapshot record the past on purpose.

## stray-file
- Looks like: session and status reports, finished plans, backups, `_old` or scratch scripts, outputs and built files under version control.
- Check: search for its name; does a script, CI job or document use it?
- Not junk when: something names or rewrites it, or the work it serves is still open.

## repeated-fact
- Looks like: one command, default or rule told in several documents or comments, so each copy goes stale alone.
- Check: which place do readers go to?
- Not junk when: each copy has a reader who will not see the others (a README for people, a file for agents, a shipped template).

## stale-doc
- Looks like: names a file, command, option or feature that is not so; an example that does not run; "new" and "currently".
- Check: look up each name; run the example where it is safe.
- Not junk when: it records the past on purpose, or marks something planned. The fix is usually to correct it.

## copied-from-code
- Looks like: directory trees and lists of every type, route or flag, kept by hand.
- Check: compare the list with the code.
- Not junk when: it is a short map that says what names do not, or the reference users consult (an API, a file format).

## padded-prose
- Looks like: praise and claims nobody measured, "it is worth noting", closing summaries, empty headings, bold everywhere, leftover chat.
- Check: cut the sentence. Did the reader lose anything?
- Not junk when: a number or example backs the claim, or it warns of real harm. One weak sign alone is no finding.

## Sources
- [Google developer documentation style: timeless documentation](https://developers.google.com/style/timeless-documentation)
- [Diátaxis: reference](https://diataxis.fr/reference/)
- [Wikipedia: Signs of AI writing](https://en.wikipedia.org/wiki/Wikipedia:Signs_of_AI_writing)
