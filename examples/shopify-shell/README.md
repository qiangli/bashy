# Shopify Shell

Add bashy to [Shopify Shell](https://shell.app/), so the assistant in Shell can
use your own computers and apps through the dhnt gateway.

> **Unverified with a live store.** Shopify publishes no page about this
> screen. The menu path below comes from third-party reports dated
> 21 December 2026, and the names may differ on yours. We have tested only our
> own side, with a stand-in client.

## Before you start

- A Shopify store you can open in Shell.
- A dhnt account with one of your computers connected. Start at
  [dhnt.io](https://dhnt.io).

## Connect

Your agent prepares the page with the address to copy:

```sh
bashy connect --gateway shopify-shell
```

The address is `https://ai.dhnt.io/mcp`. Then, in Shell:

1. Sign in and check that the store shown is the one you mean.
2. Open **Settings > Connections > Add custom MCP server** (*unverified*).
3. Paste the address. If a name is asked for, enter `bashy shapeware`.
4. Sign in to dhnt when it asks. Read the permissions before you approve.

You do steps 1 to 4 yourself. bashy does not click in Shell for you.

## Check that it works

Ask Shell: "Use the dhnt / bashy connector: list my bashy hosts and report
exactly what it returned." A pass names your own computers.

## If it does not work

| What you see | What it means |
| --- | --- |
| No **Connections** or **Add custom MCP server** | Shell changed, or your account does not have it. There is no other route we know of. |
| "You don't have access" when Shell opens | Shell refuses the store itself. Development stores were [refused for about a day](https://community.shopify.dev/t/shell-dev-stores-lost-access-on-dec-23-utc-how-should-app-developers-test-shell-connections/40884) on 23 December 2026. |
| The redirect URL is refused during sign-in | The gateway does not know Shell's sign-in address yet. Do not work around it. File it with `bashy feedback`, with the address shown and nothing else from the page. |
| The tool is "not available" | The connection was added but not signed in. Repeat step 4. |

## What each side can see

- The assistant in Shell sees what the connected tools return. Treat that as
  shared with Shopify, and connect only what you want it to see.
- The connection gives bashy no access to your store.
- Approving, delegating and undoing still come back to you in dhnt.
- To stop, remove the connection in Shell.

## What is tested

`TestGatewayConnectCatalogShopifyShellFakeGateway` takes the address from the
page above and connects a stand-in client to a fake gateway: sign-in with
PKCE, then the tool list. It says nothing about Shell itself.

## Sources

Read on 23 December 2026.

- Shopify: [Introducing Shell](https://www.shopify.com/news/introducing-shell)
  and [shell.app](https://shell.app/), which says only that you can "connect
  outside tools you already use".
- Third party, for the menu path:
  [Conspire](https://www.conspireagency.com/blogs/shopify/shopify-shell),
  [Prodofoto](https://www.prodofoto.com/blog/shopify-shell-vs-sidekick), and a
  developer in the
  [Shopify forum](https://community.shopify.dev/t/shell-dev-stores-lost-access-on-dec-23-utc-how-should-app-developers-test-shell-connections/40884),
  who reports that a remote MCP server signed in and answered.
