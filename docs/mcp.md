---
title: AI Assistants (MCP)
nav_order: 4.5
has_children: false
---

# AI Assistants (MCP)

Meerkat has a built-in [Model Context Protocol](https://modelcontextprotocol.io) server, so an AI assistant such as Claude Code or Claude Desktop can look up your contacts and write down what you tell it: "add a note for Anna Meyer that she moved to Hamburg", "who has a birthday next week?", "remind me on Friday to call Peter".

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
| `get_contact` | Shows a contact with relationships, open reminders and the latest notes and activities |
| `search` | Full-text search in contacts, notes and activities |
| `upcoming` | Lists overdue and upcoming reminders, and upcoming birthdays |
| `add_note` | Adds a note about a contact |
| `log_activity` | Records an activity with one or more contacts |
| `add_reminder` | Sets a reminder about a contact |
| `create_contact` | Adds a contact, unless someone with a similar name exists |
| `update_contact` | Changes some fields of a contact |

These tools cannot delete, archive or merge anything, and they cannot empty a field. That stays in the web app.

The API token itself is not limited to these tools: like every API token it has full access to your account through the REST API, deleting included. Give it only to an assistant you trust, and revoke it when you no longer need it.

## Names

Assistants often take dictation, and dictation spells names its own way: "Maier" for Meyer, "Catherine" for Katrin, "Annalena" for Anna Lena. `find_contacts` therefore compares how names are spelled and how they sound, and answers with the candidates and a score. The assistant is told to ask you when it is not sure who you mean, and `create_contact` refuses to add a second "Ana Maier" next to Anna Meyer until you confirm it is someone else.
