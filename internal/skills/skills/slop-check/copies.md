# Copies and old forms

## reinvented-stdlib
- Looks like: written by hand what the standard library, the platform or an installed dependency already does (search, min and max, unique, deep copy, escaping, date and path handling).
- Check: compare behaviour at the edges: empty input, order, errors.
- Not junk when: the hand-made one differs on purpose, or the library one behaves differently on this data.

## old-idiom
- Looks like: a longer or older form where the language now has a shorter one. The language files name common ones.
- Check: does the oldest version the project supports have the new form? Is the behaviour the same?
- Not junk when: it is not, on either count. A change that removes no line and no risk is worth little: list it last.

## copied-helper
- Looks like: a second helper for a job the project already has one for, often under another name in another module.
- Check: search by job, not by name; read both bodies.
- Not junk when: they follow different rules on purpose, sharing would make an import cycle, or one is a test's independent check. A copy that missed a fix is a bug.

## near-copy
- Looks like: blocks or functions alike but for a name, a constant or a line.
- Check: write the merged form first; count the net lines.
- Not junk when: they change for different reasons, or merging needs flags and branches. A wrong abstraction costs more than a copy.

## copied-literal
- Looks like: one limit, path, status name, pattern or rule written out in several places, so they can drift.
- Check: do they mean the same thing?
- Not junk when: equal by chance, a test spells it out to pin it, or two languages must each hold it.

## Sources
- [Sandi Metz, The wrong abstraction](https://sandimetz.com/blog/2016/1/20/the-wrong-abstraction)
- [jscpd, a copy detector for many languages](https://github.com/kucherenko/jscpd)
