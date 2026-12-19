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

1. Add a short server name, Streamable HTTP URL and optional bearer token. Save the list.
2. Select **Discover tools**, review the descriptions, choose trusted tools and enable the server. Save again.
3. In the assistant, select **Allow MCP tools**. A configured model is required. External tools can have side effects. Only authorize tools you trust to run automatically.

The default network policy requires public HTTPS endpoints without redirects or query parameters. Setting `BLOCKFORGEMD_MCP_ALLOW_PRIVATE=true` on the backend permits HTTP and private network destinations for all users. Only enable this in a trusted deployment. Remove a connection and save to forget its token.

## MCP Access

Access starts disabled. Select **Enable MCP access**, choose workspaces and tools, and save. Copy the token when shown. Configure a Streamable HTTP client with the displayed URL ending in `/api/mcp` and the header `Authorization: Bearer <token>`. Use HTTPS for remote access. The endpoint accepts dedicated MCP tokens only. Rotate the token to replace it, or disable access and save to revoke it.

Start with **Read only** and a narrow tool selection. Available reads are `search_pages`, `list_tasks`, `list_appointments`, `get_statistics`, `list_tags`, `get_backlinks` and `get_page`. Appointment access here covers vault pages only. Date filters use inclusive `start` and exclusive `end` in YYYY-MM-DD format. Use `limit` and `offset` for lists.

To permit writes, turn off read-only mode and explicitly select `create_page` or `update_page`. Both require a Markdown path including the workspace, such as `Default/Documents/Brief.md`, and complete Markdown content. The parent directory must exist. Updates replace the entire file. These writes can trigger normal page integrations.
