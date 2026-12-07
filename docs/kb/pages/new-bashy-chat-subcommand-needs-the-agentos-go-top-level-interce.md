---
id: 01a251b7-88ae-7271-9c44-f95bdcb7cd2f
seq: 34
form: page
type: lesson
title: New bashy chat subcommand needs the agentos.go top-level intercept
description: 'WHEN adding a bashy chat <verb> handled in-process (like hello/introduce): internal/agentos/agentos.go case chat only forwards os.Args[2]==hello to runChatCmd; every other verb falls to the yoke chat adapter and fails unknown-command. Add the verb to that intercept and to runChatCmd''s dispatch, or the sentence gate form-check fails.'
status: candidate
source:
    tool: muse-wonder-j
    episode: ep-c8819ac84b2281f2
    parent_episode: ep-e7cf84458edf28c0
created: "2026-12-07T18:15:12Z"
---
