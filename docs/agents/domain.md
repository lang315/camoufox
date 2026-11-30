# Domain docs

How the engineering skills read this repo's domain documentation before they explore the code. The layout is single-context: one glossary at the repo root.

## Before exploring, read these

- **`GLOSSARY.md`** at the repo root, if it exists.
- **`ci/tribal-rules.yml`**: the decisions this repo has already settled, each with its evidence. It takes the place of an ADR directory. Read the rules that touch the area you are about to work in.
- **`docs/bug-fixes.md`**: every fixed bug, with its root cause and what misled the investigation. Read it before investigating a bug.

If `GLOSSARY.md` does not exist, go on without it. Do not flag its absence, and do not suggest creating it up front. It is created when a term is actually settled.

## Use the glossary's vocabulary

When your output names a domain concept, in an issue title, a proposal, a hypothesis or a test name, use the term as `GLOSSARY.md` defines it. Do not drift to synonyms the glossary avoids. If the concept is not in the glossary, either you are inventing language the project does not use, or there is a real gap. Reconsider, or note the gap.

## Flag conflicts with a settled decision

If your output contradicts a rule in `ci/tribal-rules.yml`, say so explicitly instead of overriding it silently. A rule is reopened only with new evidence:

> _Contradicts `host-gpu-probe-timeout` in ci/tribal-rules.yml, but worth reopening because…_
