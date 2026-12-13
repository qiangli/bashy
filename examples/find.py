"""Search the example catalog offline. With no query, show the curated picks."""
import argparse
import json
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parent
# JSON is a YAML subset. Keep the catalog readable without a YAML dependency.
CATALOG = json.loads((ROOT / "catalog.yaml").read_text(encoding="utf-8"))


def words(text):
    return re.findall(r"[a-z0-9#+]+", text.casefold())


def search(query):
    tokens = words(query)
    if not tokens:
        return [] if query.strip() else [row for row in CATALOG if row.get("pick")]
    ignore = set("a an app apps example examples find for i in me that the to can want".split())
    need = set(tokens) - ignore
    matches = []
    for row in CATALOG:
        name = words(row["name"])
        aliases = [words(s) for s in row["aliases"]]
        category = words(row["category"])
        fields = [name, category, *aliases]
        terms = set(words(row["description"])).union(*fields)
        exact = "".join(tokens) == "".join(name)
        alias = any("".join(tokens) == "".join(a) for a in aliases)
        if not (exact or alias or (need and need <= terms)):
            continue
        score = (exact, alias, tokens == category, need <= set(name), bool(row.get("pick")))
        matches.append((score, row))
    return [row for _, row in sorted(matches, key=lambda item: item[0], reverse=True)]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("query", nargs="*")
    parser.add_argument("--json", action="store_true")
    parser.add_argument("--all", action="store_true", help="include the full catalog without a query")
    args = parser.parse_args()
    rows = CATALOG if args.all and not args.query else search(" ".join(args.query))
    if args.json:
        print(json.dumps(rows, ensure_ascii=False, indent=2))
    elif not rows:
        print("No local match. Try fewer words or --all.")
    else:
        for row in rows:
            print("{} [{}] — {}".format(row["name"], row["category"], row.get("verified", "see guide")))
            print("  " + row["description"])
            print("  " + row["path"])
            if row.get("starter"):
                print("  sh dag/starter.sh {0} ~/{0}-demo && cd ~/{0}-demo && bashy dag run".format(row["starter"]))


if __name__ == "__main__":
    main()
