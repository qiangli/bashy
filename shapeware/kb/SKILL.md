---
name: kb
description: Search the knowledge base by words and meaning (`bashy kb search --mode auto|lexical|semantic|hybrid`), prepare the local embedding model once (`bashy kb prepare`), and invoke the matching `kb_search` MCP tool.
status: draft
metadata:
  shapeware: "0.1"
---
# kb

`kb` searches curated knowledge pages across rings (repo, host, agent) plus read-only defaults.
Semantic and hybrid ranking use an in-process local encoder (`BAAI/bge-small-en-v1.5`, MIT) prepared once with `bashy kb prepare`, storing vectors in the shared `$BASHY_HOME/index/documents.db` (`kb` collection).

See `CONTRACT.md` for rules and assertions, `features.yaml` for the feature list, and `dag.md` for verification steps.
