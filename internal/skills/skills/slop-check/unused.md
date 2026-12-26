# Dead, old and unused

Every type here rests on "nobody uses this": prove it as SKILL.md section 3 says, outside users too. Where someone outside may, ask the owner.

## dead-code
- Looks like: a function, branch, class or field nothing reaches; a value written and never read; code behind a constant switch or kept "for later".
- Check: search the name and its parts; a dead-code tool gives candidates.
- Not junk when: reached by an interface, reflection, serialisation, a decorator or framework convention, another platform's build, a name built at run time, or from outside the project.

## test-only-code
- Looks like: production functions, hooks, switches or parameters that only tests use.
- Check: search for callers outside the test files.
- Not junk when: it is the way to fix the clock, a path or the order of a race in tests, or a package made to support tests. Often the fix is to move it to the tests, not to delete it.

## unused-export
- Looks like: a public or exported name used only inside its own module.
- Check: search every importer.
- Not junk when: the project is a library or plugin and the name is its public face; serialisation, reflection or an interface needs it public. The gain is small unless hiding it shows dead code.

## unused-setting
- Looks like: an option, config key, flag or environment variable that nothing outside tests sets, so one value ever runs.
- Check: search for every place that sets it, in docs, deploy files and examples too.
- Not junk when: a user or operator can set it (documented, on screen, on the command line), or a saved file may hold it.

## unused-parameter
- Looks like: a parameter never read or always given one value; a result no caller takes.
- Check: see every call site, tests included.
- Not junk when: an interface, callback, override or published signature fixes it; some caller or test passes another value; it is the language's way to take an optional argument and callers use it. If you have not seen every call, it is no finding.

## compat-for-nobody
- Looks like: an old name, alias, route, field or wrapper kept after a rename "for compatibility"; old and new forms both written or accepted.
- Check: who could still send or call the old form? Look at release tags, published versions, running clients, scripts and saved data.
- Not junk when: any release, outside caller or stored file can have the old form, or a document or test says the old form is kept. Remove it only when none can; if unsure, ask the owner.

## old-format-reader
- Looks like: reading or upgrading of a saved layout that only development builds ever wrote.
- Check: find in the history when the writer changed, and whether any release or deployed copy wrote the old layout.
- Not junk when: any release, deployment or user's machine can hold the old form, or a document promises the upgrade. Removing it loses data without a sound, so without proof that no such file can exist, ask the owner.

## orphan-name
- Looks like: a name with nobody on the other side: a route nothing calls, a field sent and never read, an element id or style class nothing refers to.
- Check: search both ends, and the parts of names that are built (`"btn-" + kind`).
- Not junk when: an outside client, a script or a test uses it, or it is set from data.

## Sources
- [The Go blog: finding unreachable functions with deadcode](https://go.dev/blog/deadcode)
- [Martin Fowler, Yagni](https://martinfowler.com/bliki/Yagni.html)
- [Pete Hodgson, Feature toggles](https://martinfowler.com/articles/feature-toggles.html)
- [Knip: unused files, exports and dependencies](https://knip.dev/)
