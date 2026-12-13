# Find an example first

When someone asks for an app by name, category or task, search locally before
looking online. From this directory run `python3 find.py --json "task words"`
or read `catalog.yaml` directly. Try a shorter phrase or synonym before
concluding there is no match. With no query, the helper returns curated picks.

Open the matching entry file. Prefer an exact requested app, otherwise choose
a suitable verified pick. Explain the fit and any setup gaps. Distinguish
a working dashboard from a preview, a CLI help check or a package build.
For example, InvenTree previews parts inventory while Software inventory
checks installed tools.

For a pinned starter, follow [README.md](README.md) and its DAG. Use a fresh
destination outside this repo. Other examples have their own entry files.
Reuse a working checkout when available. Discovery alone does not request
installation or execution. Search externally when the user requests it,
the catalog lacks a suitable match, or current facts need verification.
