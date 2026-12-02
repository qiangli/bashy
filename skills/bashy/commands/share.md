---
name: share
description: Hand a link to a phone or browser user (QR code) and manage who may open a host app. For sharing documents with a member or circle, use share-docs.
---

# share — hand over a link, or admit members to an app

`bashy share qr URL` prints a URL and a terminal QR code for it. Nothing is
published: the link only reaches whoever can already open it. `share add`,
`share ls`, `share rm` and `share who` manage which members may open a host
app.

```sh
bashy share qr https://example.com/page
bashy share ls
```

To share documents (collect files from mail, a drive, a repository, a
folder or a URL, have the person approve them on a form, and deliver each to
chosen members or circles as a reference that expires), use the example
command `share-docs`:

```sh
bashy share-docs --skill
bashy kb show share-documents-with-a-person-or-circle-share-docs
```
