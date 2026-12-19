# MCP server ideas for a personal knowledge base

Use this wishlist to decide which sources would add information your Markdown vault lacks. These are candidates for [MCP Servers](assistant.md#mcp-servers). None are enabled automatically. You can already ask about tasks, notes and appointments in the local index without adding any server. Google Calendar sync remains independent.

## Where to start

| Source | Example question | First permission to look for |
| --- | --- | --- |
| [GitHub](https://github.com/github/github-mcp-server/blob/main/docs/remote-server.md) | Which pull requests did I merge last week? | Search pull requests in selected repositories |
| [Tavily web search](https://docs.tavily.com/documentation/mcp) | What alternatives are there to this backup tool? | Search public pages |
| Paperless-ngx | Which electricity bills did I receive last year? | Search document metadata |
| Linkwarden | Where did I save that article on Kubernetes networking? | Search bookmarks in selected collections |

For a self-hosted library, start with Paperless-ngx or Linkwarden. For software projects, GitHub is a useful first connection. Use public search for new research and keep private document contents out of search queries.

## Other useful sources

| Source | Example question | Suggested scope |
| --- | --- | --- |
| Gmail | Where is the hotel confirmation for Porto? | Search a travel label |
| Google Drive | Which insurance document was updated most recently? | List files in a selected folder |
| Nextcloud | What files are in the renovation project? | Read a shared project folder |
| Immich | Which albums contain photos from Madrid? | Search album metadata |
| Home Assistant | What was the electricity meter reading yesterday? | Read selected sensors |
| Actual Budget | How much did I spend on restaurants last month? | Read category totals |
| FreshRSS or another RSS reader | Which unread articles mention Linux? | Search feed entries |
| Context7 | How do I configure routing in this library version? | Look up library documentation |

## Before connecting

1. Check for a maintained MCP implementation for that service. Some may need a separate adapter. These suggestions do not imply a verified connector, a particular permission model or a working endpoint.
2. Check transport and authentication. BlockForgeMD supports Streamable HTTP with an optional bearer token. OAuth-only sign-in, local stdio processes, custom API-key headers and keys in URL query strings require a compatible gateway or additional client support.
3. Give the remote credential the smallest read scope available. The [MCP Access](assistant.md#mcp-access) keys issued by BlockForgeMD are for clients reading your vault. Use the remote service’s own credential for outbound connections.
4. Save the connection, discover its tools and approve only the ones you trust. Try a single question with **Allow MCP tools**. The assistant currently calls one tool per question. Combining several sources into a weekly review would require separate queries.
