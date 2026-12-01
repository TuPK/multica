# Delegora Fanpage: marketing plan (organic first)

## Goal

Grow the Fanpage's real audience and conversations without paid ads for now. Ads stay off until the owner adds a payment method and asks for them.

## What the API can and cannot do

| Route | Automated? | How |
| --- | --- | --- |
| Post to the Delegora Page | Yes | `meta.mjs publish`, only after approval in chat |
| Read Page posts and engagement | Yes | `meta.mjs posts` |
| Research interests and audience size | Yes, free | `meta.mjs audience "<keyword>"` (Targeting Search, no spend) |
| Reply to comments on the Page | Yes, with approval | Planned next step |
| Post into Facebook groups | No | Groups API was removed in 2024 (see sources below) |
| Message strangers or send bulk DMs | No | Not allowed; also spam |
| Like, comment, or follow as fake engagement | No | Violates Meta policy |

Sources for the group restriction: [Meta removes Facebook Groups API (techpoint)](https://techpoint.africa/2024/02/06/meta-facebook-disrupts-scheduling), [Graph API v19 group deprecation thread](https://developers.facebook.com/community/threads/2076398286093257/). These are secondary sources. Check Meta's current changelog before relying on them.

## How reach works without ads

1. **Page-first content.** Short, useful posts about getting work done with people and agents. Questions and polls, because comments drive reach.
2. **Reply fast.** Answer every comment within a day. This is a real engagement, and it is allowed.
3. **Community by hand.** Owner joins relevant groups and shares a Delegora post or a question, in the owner's own account. The assistant drafts the text for each group. The owner does the posting. This is manual and is the only group route that stays within policy.
4. **Learn from data.** Each week, pull `posts` and compare likes, comments, and shares. Repeat the formats that work.

## Cadence to start

- 3 Page posts per week (for example Tuesday, Thursday, Saturday).
- Comment replies within 24 hours.
- One weekly review: `posts 10`, pick the best format, adjust the next week.

## Content pillars

- **Tips:** how to write a clear task for a person or an agent.
- **Questions and polls:** get opinions on which work to hand off first.
- **Product:** short explanations of one feature at a time, only features that exist.

## Guardrails

- Nothing is published before the owner approves it in chat.
- No claims about results, customers, or features that are not true.
- No fake engagement, no bulk messages, no posting to groups by automation.
