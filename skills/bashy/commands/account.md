---
name: account
description: Host-local account inventory — list/show/add/set/rm/restore accounts, discover and refresh from providers, cached usage and resources, resolve, and a JSON schema.
---

# account

`account` keeps a host-local inventory of provider accounts. Cached reads (`list`, `show`, `schema`, `usage`, `resources`) touch only the local store and snapshots; provider calls are confined to `discover` and `refresh`.

```
account list [--category C] [--provider P] [--team T] [--status S] [--json] [--fields a,b]
account show ID [--json] [--fields a,b]
account add ALIAS [--kind K] [--user U] [--endpoint E] [--credential REF] [--json]
account set ID [--set key=value]... [--unset key]... [--json]
account rm ID [--force] [--json]
account restore ID [--json]
account discover [--dry-run] [--json] [--fields a,b]
account refresh ID | --all [--json] [--fields a,b]
account usage ID [--period day|week|month] [--json] [--fields a,b]
account resources ID [--json] [--fields a,b]
account resolve ID --for OP [--json] [--fields a,b]
account schema [--json]
```

Set `BASHY_HOME` to relocate the store. `--json` emits the versioned envelope; errors are also JSON on stderr.

See `bashy account --help` and `bashy help common-options`.
