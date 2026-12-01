# Delegora Fanpage marketing

Tooling for the Delegora Facebook Page. Content goes through draft, approval, and publish. Nothing is published before the owner approves it.

## Setup

Set these in the shell or a local env file that is not committed:

```bash
export DELEGORA_META_SYSTEM_TOKEN='...'   # system user token (delegora-api)
export DELEGORA_FB_PAGE_ID=...                 # Fanpage id
```

Never paste the token into chat, commit it, or write it to `drafts.json`.

## Commands

```bash
node marketing/meta.mjs page                 # Page name, link, follower count
node marketing/meta.mjs posts 10             # recent posts with likes, comments, shares
node marketing/meta.mjs draft "text" [--link URL] [--note "why"]
node marketing/meta.mjs list                 # all drafts and their status
node marketing/meta.mjs approve <id>         # record approval (after owner says yes)
node marketing/meta.mjs publish <id>         # publishes an approved draft only
```

Drafts are stored in `marketing/drafts.json` with status `draft`, `approved`, or `published`.

## Approval flow

1. The assistant drafts a post with `draft`, and shows the text in chat.
2. The owner approves or asks for changes in chat.
3. Only after an explicit yes does the assistant run `approve`, then `publish`.

`publish` refuses any draft that is not approved.

## Scope

- Posts only to the Delegora Fanpage.
- Reads Page posts and engagement counts.
- Does not buy or fake likes, comments, or followers.
- Does not message people or post to other groups or pages through the API. Outreach to other groups is done by the owner, using drafts from this tool.
- Ads are out of scope until the owner asks for them.
