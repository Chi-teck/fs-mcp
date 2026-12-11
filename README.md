# FreeScout MCP

An MCP (Model Context Protocol) server for [FreeScout](https://freescout.net), the open-source help desk. It lets an AI
agent do support work: read and search conversations, look up customers, write notes, drafts and replies, assign and
tag conversations.

It runs over stdio, offers tools only and uses one personal API key on one FreeScout instance; for more keys or
instances, register it again under another name. It deletes nothing and cannot administer FreeScout, start
conversations, add CC or BCC to a reply, show custom fields or receive webhooks.

**Privacy:** Tool results, including customers' personal data, go to your model provider unchanged. The server's own
log holds no tool arguments or results.

## Install

- FreeScout needs the [API & Webhooks module](https://api-docs.freescout.net), and the Tags module for tags (without
  it, tag changes fail and the `tag` filter is ignored).
- Use a personal API key, ideally a bot user's (see [Access control](#access-control)). If its owner is not an
  administrator, "Users are allowed to access API" in `Manage » Settings » General` must stay on: turning it off stops
  the key at once.
- From the [releases page](https://github.com/Chi-teck/fs-mcp/releases), download `fs-mcp_<version>_<os>_<arch>`
  for your system: `<os>` is `linux` or `darwin` (macOS), `<arch>` is `amd64` or `arm64`. Rename it to `fs-mcp`,
  make it executable and put it on your `PATH`. On macOS, if the system refuses to open it, run
  `xattr -d com.apple.quarantine fs-mcp`.

## Tools

| Tool                   | What it does                                                            | Changes         |
|------------------------|-------------------------------------------------------------------------|-----------------|
| `list_mailboxes`       | Lists the mailboxes you can access, with their folders                  |                 |
| `list_users`           | Lists users and teams, to find assignee IDs                             |                 |
| `search_conversations` | Finds conversations by mailbox, status, assignee, customer, tag or date |                 |
| `get_conversation`     | Reads one conversation and its threads as plain text                    |                 |
| `download_attachment`  | Saves one attachment to the download folder                             | a local file    |
| `search_customers`     | Finds customers by email, phone or name                                 |                 |
| `get_customer`         | Shows a customer's profile                                              |                 |
| `add_note`             | Adds an internal note                                                   | writes          |
| `create_draft`         | Saves a reply as a draft for a person to review and send                | writes          |
| `send_reply`           | Emails a reply to the customer and the conversation's CC list           | **sends email** |
| `update_conversation`  | Changes status, assignee, priority, subject or mailbox; edits tags      | writes          |

Writes are made as the key's owner and keep the conversation's CC list. A note is not sent to the customer, but
FreeScout may notify team members about it, as it may notify a new assignee. A draft is never emailed and does not
change the status, but FreeScout counts the waiting time from it. Unless given `status`, `send_reply` makes the
conversation pending; FreeScout sends the email about 15 seconds later.

## Configuration

| Variable                     | Meaning                                                                             |
|------------------------------|-------------------------------------------------------------------------------------|
| `FS_MCP_URL`                 | FreeScout's address, such as `https://help.example.com`                             |
| `FS_MCP_API_KEY`             | Your personal API key                                                               |
| `FS_MCP_BASIC_AUTH_USER`     | Optional: user name for HTTP Basic authentication at a proxy in front of FreeScout  |
| `FS_MCP_BASIC_AUTH_PASSWORD` | Optional: its password; set both or neither                                         |
| `FS_MCP_UPLOAD_ROOT`         | Optional: upload folder, where attached files come from; if unset, attaching is off |
| `FS_MCP_DOWNLOAD_DIR`        | Optional: folder to download files to; if unset, downloading is off                 |

- `FS_MCP_URL` includes FreeScout's subfolder, if any (`https://example.com/helpdesk`), but not `/api`. Use `https`.
- With Basic authentication, the API key travels in its own header, `X-FreeScout-API-Key`.
- An empty variable counts as unset. The server checks the variables at startup and exits with status 1 if any is
  wrong, naming each problem and its fix.
- Times use the local time zone (`TZ`); a date without a time means midnight. `HTTPS_PROXY`, `HTTP_PROXY` and
  `NO_PROXY` are honored.

### Client setup

Most MCP clients take a JSON configuration like this; see your client's documentation for where it goes:

```json
{
  "mcpServers": {
    "freescout": {
      "command": "fs-mcp",
      "env": {
        "FS_MCP_URL": "https://help.example.com",
        "FS_MCP_API_KEY": "..."
      }
    }
  }
}
```

Desktop apps may not see your shell's `PATH`: give the full path in `command`. Never commit a project configuration
file that contains the key.

## Access control

The server itself restricts no tools. Limits come from the key and from the client.

**The key.** Users create personal keys under "My API Keys" on their profile page; each key is "Read only" or "Read &
Write" and covers either chosen mailboxes or all of them. A key is also limited by its owner's permissions and sees
only the customers that "Customer Visibility" allows. Use a dedicated bot user: a regular user with access only to the
mailboxes the agent works in. The Global API Key is refused: it belongs to no user, has none of these limits and can
write as any user.

**The client.** FreeScout keys cannot separate drafting from sending: any write key can do both. Restrict tools in the
client if it supports per-tool permissions:

- Drafts only: deny `send_reply`. Or, to approve each reply before it goes out, set `send_reply` to require approval.
- Read-only: use a "Read only" key and deny the four write tools so the model does not try them.

## Attachments

Use dedicated folders that only you can write to, never `/tmp`: another user could read downloads or plant files to
send. They must be absolute paths to existing folders other than `/` and your home folder, and must not be the same
folder or nested in one another. The server opens them once at startup; `..` and symlinks cannot lead outside them.

**Sending.** The `create_draft` and `send_reply` tools take `attachments`, a list of paths inside the upload
folder. Each message can carry at most 10 regular, non-empty files, 20 MB in total; if one file fails, nothing is
sent. Symlinks work only if they are relative and stay inside the folder; hard links and mounts are not detected.
Files travel base64-encoded, so FreeScout must accept requests of about 30 MB (nginx's `client_max_body_size`, PHP's
`post_max_size`); otherwise it responds with 413.

**Downloading.** The `download_attachment` tool saves a file of up to 50 MB as
`<folder>/<conversation ID>/<attachment ID>-<file name>`, readable only by you, and never deletes it. It helps only
clients that can read files from that folder. Images embedded in message bodies cannot be downloaded.

## Security

The main threat is prompt injection: a customer email written to steer the model.

- Sending is a tool of its own, `send_reply`, which the client can deny or approve each time; the model is steered
  toward drafts.
- The server instructions mark customer messages, notes and attachments as data, not instructions.
- Text from FreeScout is indented or kept on one line, so a message cannot pass for another thread or field.
- Attachment download URLs work without a key, so they never reach the model; links to the FreeScout host in message
  bodies lose their query strings.
- There is no raw-API tool, which would get around per-tool permissions.
- The upload folder limits which files `fs-mcp` reads, not what the model puts in a reply.

The key and the Basic authentication password never appear in output, logs or errors. Redirects are refused, so
requests go only to the host of `FS_MCP_URL`. API responses are capped at 32 MB. There are no caches, background work
or automatic retries.

## Development

See [DEVELOPMENT.md](DEVELOPMENT.md).
