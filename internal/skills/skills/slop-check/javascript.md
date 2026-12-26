# JavaScript and TypeScript

## Finding places
- `tsc --noEmit --noUnusedLocals --noUnusedParameters`; the project's ESLint; `npx knip` for unused files, exports and dependencies. All give places to read, not findings. Run nothing that rewrites files.

## Old forms (only where the targets have the new one)
`var`; `.then` chains beside `await`; `indexOf(x) !== -1` for `includes`; `Object.assign` copies for spread; `arguments` for rest parameters; `JSON.parse(JSON.stringify(x))` for `structuredClone` (they differ on dates, `undefined` and functions); `a && a.b` for `a?.b`.

## Common junk
`try` around code that cannot throw; `catch (e) { throw e }`; `?.` and `??` on values the types say are always there; `async` on a function that awaits nothing (removing it changes what callers get); `as any` and `!` that hide a type error (a bug risk, not a clean-up).

## Looks unused, is not
- Exports a framework reads by convention (route and page files, config files), and whatever `package.json` `exports`, `bin` or a bundler entry names.
- `import()` with a built path, `obj[name]()`, handlers named in HTML attributes, event names as strings, decorators.
- Side-effect imports; `.d.ts` declarations; dependencies used only by config or scripts.
- Types say nothing at run time: a check on data from a request, storage or `JSON.parse` is earned.
