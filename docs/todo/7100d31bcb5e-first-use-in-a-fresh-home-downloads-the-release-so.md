---
id: 7100d31bcb5e
kind: bug
title: 'first use in a fresh home downloads the release source and Go modules: about 120 MB plus more than 3 GB'
seq: 3417
status: todo
priority: p1
created: 2026-12-07T11:45:49.092425Z
---

Observed 2026-12-07 with the installed dev build while trial-running the dhnt sentences with HOME set to an empty folder and no Go settings inherited: bashy kb search, bashy inbox and bashy meet consult --help printed 'go: downloading ...' lines; afterwards the folder held .bashy/src (120 MB), go/pkg (1.8 GB) and a Go build cache (1.6 GB). Not traced: which command triggers the fetch and the compile, and whether a release build does the same. Expected for a new user: the first commands on the dhnt list answer in seconds without a multi-gigabyte download, or say first what will be downloaded and why. Check: time and disk use of the ten starter sentences in an empty home with a release build.
