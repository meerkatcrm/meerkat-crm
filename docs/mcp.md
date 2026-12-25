---
title: AI Assistants (MCP)
nav_order: 4.5
has_children: false
---

# AI Assistants (MCP)

Meerkat has a built-in [Model Context Protocol](https://modelcontextprotocol.io) server, so an AI assistant such as Claude Code or Claude Desktop can look up your contacts and write down what you tell it: "add a note for Anna Meyer that she moved to Hamburg", "who has a birthday next week?", "remind me on Friday to call Peter", "Anna said she would like an espresso machine, keep that as a gift idea".

It is **off by default**, for every user. While it is off the endpoint refuses every request.

## Turning it on

1. In the web app, open **Settings** > **Integrations** and switch on **Allow AI assistants to connect**.
2. Create an **API token** on the same page.
3. Add the server URL shown there to your assistant, with the token as Bearer token.

For Claude Code:

```bash
claude mcp add --transport http meerkat https://crm.example.com/api/v1/mcp --header "Authorization: Bearer meerkat_..."
```

Any client that speaks MCP over HTTP ("Streamable HTTP") and can send a header works the same way. Sign-in through OAuth, which the connectors of some hosted assistants require, is not supported yet.

To cut an assistant off, revoke its token or turn the switch off.

## What an assistant can do

| Tool | What it does |
|---|---|
| `find_contacts` | Finds contacts by a name that may be misspelled or misheard |
| `get_contact` | Shows a contact with relationships, life events, gifts, open reminders and the latest notes and activities |
| `search` | Full-text search in contacts, notes, activities and gifts |
| `upcoming` | Lists overdue and upcoming reminders, and upcoming birthdays |
| `add_note` | Adds a note about a contact |
| `log_activity` | Records an activity with one or more contacts |
| `add_reminder` | Sets a reminder about a contact |
| `add_gift` | Writes down a gift idea for one or more contacts, or a gift given to or received from them |
| `create_contact` | Adds a contact, unless someone with a similar name exists |
| `update_contact` | Changes some fields of a contact |

These tools cannot delete, archive or merge anything, and they cannot empty a field. For that there is the full server, or the web app.

## The full server

The tools above are few on purpose: an assistant reads the whole tool list at the start of every conversation. When you need more, there is a second server at the same URL with `/full` at the end. It has the tools above and these:

| Tool | What it does |
|---|---|
| `update_note` | Changes a note's text or date |
| `update_activity` | Changes an activity |
| `update_reminder` | Changes a reminder's message, date or recurrence |
| `complete_reminder` | Marks a reminder as done, or skips it. One that happens once is removed, as in the web app |
| `update_gift` | Changes a gift, such as an idea that was given |
| `save_relationship` | Adds or changes a relationship of a contact |
| `save_life_event` | Adds or changes a life event |
| `save_job` | Adds, changes or ends a job in the employment history |
| `set_archived` | Archives a contact, which deletes its reminders, or brings it back |
| `clear_fields` | Empties fields of a contact. What was in them is gone. The employer and job title follow the current job: end it with `save_job` |

Its tool list is about twice as long. Add it as a second server next to the first, and turn it on in your assistant only for the conversations that need it:

```bash
claude mcp add --transport http meerkat-full https://crm.example.com/api/v1/mcp/full --header "Authorization: Bearer meerkat_..."
```

Both servers are behind the same switch in the settings and take the same API token. The full server cannot delete a contact, note, activity or gift, and cannot merge contacts. That stays in the web app.

The API token itself is not limited to these tools: like every API token it has full access to your account through the REST API, deleting included. Give it only to an assistant you trust, and revoke it when you no longer need it.

## Names

Assistants often take dictation, and dictation spells names its own way: "Maier" for Meyer, "Catherine" for Katrin, "Annalena" for Anna Lena. `find_contacts` therefore compares how names are spelled and how they sound, and answers with the candidates and a score. The assistant is told to ask you when it is not sure who you mean, and `create_contact` refuses to add a second "Ana Maier" next to Anna Meyer until you confirm it is someone else.
