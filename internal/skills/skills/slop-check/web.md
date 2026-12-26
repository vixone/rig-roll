# Web pages

HTML, CSS and scripts that work on the page. The agreed look (design file, mockups, style guide) decides what is wanted; a change of look is the owner's call. Never junk: escaping and text-only insertion, the content security policy, labels that assistive technology needs. Look at the page before and after a change: tests rarely see layout.

## css-override
- Looks like: a fix appended instead of made: the same selector again far below, `!important`, a z-index one higher than the last.
- Check: find every rule that hits the element.
- Not junk when: the repeat is in a media query or a theme, or `!important` beats an inline style or serves hidden, print or reduced motion.

## css-leftover
- Looks like: declarations that do nothing: a property twice, a longhand wiped by a shorthand, a wrapper element with no job.
- Check: switch it off in the browser; does anything move at any width?
- Not junk when: a fallback pair on purpose, a reset of an inherited value, a unit needed inside `calc()`.

## off-token-value
- Looks like: a raw colour, size or radius beside the variables that hold it; inline styles with fixed values.
- Check: is there a variable with this value and meaning?
- Not junk when: it is the variable's definition, computed at run time, a hairline border, or a size the design fixes. Changing to a near value changes the look.

## repeated-markup
- Looks like: the same HTML, long class list, request-and-error pattern or rule body written again.
- Check: do the copies change together?
- Not junk when: they only look alike, sit in different states or breakpoints, or sharing needs a flag per place.

## listener-leak
- Looks like: an event listener, observer or interval added on every render or call and never removed.
- Check: how often does the adding line run?
- Not junk when: added once at load, the same named function (the browser drops repeats), `{once: true}`, or on an element that is thrown away. A real leak or double action is a bug.

## redundant-aria
- Looks like: a role the element already has, a label that repeats the visible text, a `div` made to act as a button.
- Check: what does the native element give?
- Not junk when: an icon-only control needs its name, the role differs from the native one, or it works round a browser's known gap.

## needless-ui
- Looks like: decoration, reassurance and controls with no job: "don't worry", a confirm for what can be undone, a Refresh button for what updates itself, raw ids shown to users.
- Check: what can the user no longer do without it?
- Not junk when: the agreed design asks for it, it carries state, or it guards what cannot be undone. Report it; the owner decides.

## Sources
- [ARIA in HTML](https://www.w3.org/TR/html-aria/)
- [ARIA authoring practices: read me first](https://www.w3.org/WAI/ARIA/apg/practices/read-me-first/)
- [MDN: addEventListener](https://developer.mozilla.org/en-US/docs/Web/API/EventTarget/addEventListener)
- [Stylelint rules](https://stylelint.io/user-guide/rules/)
