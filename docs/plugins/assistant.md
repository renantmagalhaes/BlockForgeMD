# AI Assistant

Open the sparkle icon below Search or go to **Settings → Plugins → AI Assistant**. Try “Give me all the appointments I had last month” with the checkboxes off. No account or model key is needed beyond your BlockForgeMD login.

- **Appointments** lists all pages with a `dueDate` in the active workspace, including deadlines. The assistant and MCP read the local Markdown index. [Google Calendar sync](google-calendar.md) runs independently.
- **Overdue tasks** finds task pages due before today outside common completed columns such as Done or Closed. Task dates are due dates, including for completed tasks. Inline checklists are separate.
- **Search for design**, **List tags** and **Workspace statistics** also run locally. Local lists show up to 100 matches per page. Dates use the browser time zone and weeks start Monday.

Each question is independent. The assistant runs one tool per question. If the local parser cannot handle a question, the configured model receives the question and tool descriptions to select a tool. Without a provider, the assistant suggests a local query. The assistant can only read built-in tools.

**AI summary** sends up to 16,000 bytes of the returned page of results to the model. This may include private content. **Allow MCP tools** sends approved external tool descriptions to the model and lets it invoke a selected tool with generated arguments. These options remain selected until you clear them or close the dialog. Token counts come from provider responses.

## LLM Providers

Choose one active provider under **Settings → Plugins → LLM Providers**, enter its model ID and save. Hosted options are OpenCode Go, OpenCode, DeepSeek, OpenRouter and OpenAI. Use a model that supports JSON responses through chat completions. Availability and charges depend on your account. Changing hosted providers requires a new key. This configuration is separate from AI Auto Tags.

For Ollama, enter an installed model name. The backend connects to `http://127.0.0.1:11434` by default. Set the server environment variable `OLLAMA_HOST` to a reachable base URL when running in a container. Provider and remote MCP credentials are encrypted per user.

## MCP Servers

See [MCP server ideas for a personal knowledge base](mcp-server-ideas.md) for a wishlist, example questions and a compatibility checklist.

1. Add a short server name, Streamable HTTP URL and optional bearer token. Save the list.
2. Select **Discover tools**, review the descriptions, choose trusted tools and enable the server. Save again.
3. In the assistant, select **Allow MCP tools**. A configured model is required. External tools can have side effects. Only authorize tools you trust to run automatically.

The default network policy requires public HTTPS endpoints without redirects or query parameters. Setting `BLOCKFORGEMD_MCP_ALLOW_PRIVATE=true` on the backend permits HTTP and private network destinations for all users. Only enable this in a trusted deployment. Remove a connection and save to forget its token.

## MCP Access

MCP Access lets an external client query BlockForgeMD. The endpoint requires a dedicated bearer token even when you are signed in. No keys are created by default.

### Connect a client

1. Open **Settings → Plugins → MCP Access → New key**. Give each client a unique name, such as **OpenCode laptop**.
2. Select at least one workspace and one tool. Leave **Read only** checked for searches. Optionally select an expiration in local time. An empty field means no expiration.
3. Select **Generate key**. Copy the token before leaving the screen. BlockForgeMD stores only its hash, so a lost token requires rotation.
4. Configure the client for Streamable HTTP using the displayed URL ending in `/api/mcp`. Send `Authorization: Bearer <token>` on every request. Use HTTPS for remote connections and keep credentials out of URLs and version control.
5. Connect and list tools from the client. Select **Refresh** in MCP Access to check its last use.

### Manage keys

- **Edit** changes the name, expiration and permissions on the existing token. Use **Rotate** if the old client should lose access.
- **Rotate** invalidates the old token for new requests, preserves permissions and expiration, and resets last use. Update the client with the new token.
- **Revoke** removes the key. Other clients with separate keys continue working. Revoke all keys to disable access. Expired keys cannot be edited or rotated. Revoke them and create replacements as needed.
- **Last used** tracks authenticated requests, including tool discovery. **Access history** shows the latest 100 key changes and executed tool calls across your keys, including timestamps, key names and outcomes. Revoking a key leaves these entries in history. Arguments, results, tokens and unsuccessful sign-in attempts are excluded. This is a recent activity view, not a complete audit log.

On upgrade, an existing active token appears as **Original key** with its original permissions and no expiration. Existing clients can keep using it. If several clients share it, issue separate keys, switch each client over and then revoke the original.

### Tool permissions

Start with **Read only** and a narrow tool selection. Available reads are `search_pages`, `list_tasks`, `list_appointments`, `get_statistics`, `list_tags`, `get_backlinks` and `get_page`. Appointment access here covers vault pages only. Date filters use inclusive `start` and exclusive `end` in YYYY-MM-DD format. Use `limit` and `offset` for lists.

To permit writes, turn off read-only mode and explicitly select `create_page` or `update_page`. Both require a Markdown path including the workspace, such as `Default/Documents/Brief.md`, and complete Markdown content. The parent directory must exist. Updates replace the entire file. These writes can trigger normal page integrations.

### Management API

Use the normal authenticated BlockForgeMD API for `/api/plugins/mcp-access/config`. The dedicated MCP token works only at `/api/mcp`.

- **GET** returns `keys`, `availableTools` and `history`. Timestamps use Unix seconds. Key IDs identify records and cannot authenticate a client.
- **POST** accepts an `action` and returns `id` and `token`. Only `create` and `rotate` return a nonempty token. This replaces the old single-token configuration payload.

Generate a read-only key with this request body.

```json
{
  "action": "create",
  "name": "OpenCode laptop",
  "workspaces": ["Default"],
  "tools": ["list_tasks", "list_appointments"],
  "readOnly": true,
  "expiresAt": null
}
```

For `update`, include the key’s `id` and the complete replacement configuration. Set `expiresAt` to a future Unix timestamp in seconds or `null` for no expiration. Omitting it clears expiration. For rotation or revocation send only the action and ID, for example `{"action":"rotate","id":"<key-id>"}` or `{"action":"revoke","id":"<key-id>"}`.
