# Modifications

BookMeet is a modified fork of [Calnode](https://github.com/calnode/calnode), which is
licensed under the Apache License, Version 2.0 (see [LICENSE](LICENSE)). It is not the
official Calnode project. Calnode's copyright, licence and credit notices are kept as they
were.

As section 4(b) of the licence asks, this file and a notice in each changed file say what
BookMeet changed.

**Base:** Calnode 0.13.0 (`5c1e4c1`, 2026-11-03), plus the upstream changes merged since.
**Changed by:** BookMeet, from November 2026 on. The history of every change
is in this repository's commits and in [CHANGELOG.md](CHANGELOG.md).

## Files that carry a notice

Every source file BookMeet changed from Calnode starts with this line, in that file's
comment style:

> Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.

## Changed files that cannot carry a notice

These are JSON, which takes no comments, or documents and images where a line would show to
readers. BookMeet changed each of them from Calnode's version:

- `CHANGELOG.md`
- `CLAUDE.md`
- `DEPLOY.md`
- `README.md`
- `docs/ARCHITECTURE.md`
- `docs/VIDEO.md`
- `docs/ZOOM.md`
- `frontend/TESTING.md`
- `frontend/package.json`
- `frontend/static/favicon.svg`
- `internal/i18n/locales/de.json`
- `internal/i18n/locales/el.json`
- `internal/i18n/locales/en.json`
- `internal/i18n/locales/es.json`
- `internal/i18n/locales/fr-CA.json`
- `internal/i18n/locales/fr.json`
- `internal/i18n/locales/it.json`
- `internal/i18n/locales/nl.json`
- `internal/i18n/locales/pt.json`
- `internal/i18n/locales/sv.json`

## Files BookMeet added

Files that are not in Calnode at all (for example the personal booking assistant, the
organisations package, the MCP card and guide, and later migrations) are BookMeet's own
work, under the same licence. `git log --diff-filter=A` lists them.
