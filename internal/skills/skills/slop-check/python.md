# Python

## Finding places
- `ruff check --no-fix --select F,B,SIM,UP,T20 .` (unused names, traps, longer forms, prints); `vulture .` for dead code. Both guess: read each hit. Use them only if they are there or may be installed outside the project.
- `python -W error -c "import package"` and the project's type checker help after a removal, but a name looked up by string fails only when it runs.

## Old forms (only if `requires-python` has the new one)
`"%s" %` and `.format` for f-strings; `typing.List`, `Dict` for `list`, `dict` (3.9); `Optional[X]` for `X | None` (3.10); `class X(object)`; `super(X, self)`; `os.path` chains for `pathlib` (check types the callers get).

## Common junk
`except Exception: pass`; `hasattr`, `getattr` with a default, or `isinstance` checks on values the code itself made; `dict.get(k, "")` for a key that is always there; docstrings that repeat the signature.

## Looks unused, is not
- Functions a decorator registers: routes, commands, signals, tasks, fixtures.
- pytest fixtures used by parameter name; `conftest.py`.
- Names reached by `getattr`, `globals()`, plugin entry points in `pyproject.toml` or `setup.py`, or settings strings such as `"package.module.Class"`.
- Re-exports in `__init__.py` and names in `__all__`: a public API.
- Framework hooks called by name (`save`, `clean`, `setUp`, `visit_*`, dunder methods), imports for side effects, imports under `TYPE_CHECKING`.
