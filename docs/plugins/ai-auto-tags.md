# AI Auto Tags

AI Auto Tags adds contextual tags to the YAML front matter of Markdown pages. It supports Ollama, OpenRouter, OpenCode, and OpenCode Go.

## Providers and privacy

- **Ollama** sends document content only to the self-hosted Ollama endpoint you configure.
- **OpenRouter** sends document content to OpenRouter and the model provider it routes your request to. Review OpenRouter's privacy and data policies before using it with sensitive documents.
- **[OpenCode](https://opencode.ai/docs/console/models/)** uses Console credits. The picker excludes free chat models reserved for the OpenCode client.
- **[OpenCode Go](https://opencode.ai/docs/console/go/)** uses the Go subscription catalog. Check the subscription’s client and usage requirements before enabling automatic tagging.

Both OpenCode options send up to 3,500 bytes of the Markdown body and relevant workspace tags to OpenCode for classification. Model availability depends on your account and workspace policies. Fetching the public model list sends no document content or API key and does not verify access.

Each BlockForgeMD account has its own settings. The server encrypts Ollama endpoints and API keys at rest. Each hosted provider has a separate saved key. Switching providers clears the key input. Leave it empty to reuse that provider’s saved key.

## Setup

1. In **Settings → Plugins → AI Auto Tags**, choose your provider.
2. For Ollama, enter an endpoint reachable from BlockForgeMD (for example `http://10.0.10.11:11434`). For OpenRouter, enter an API key. For either OpenCode option, use an [OpenCode Console API key](https://opencode.ai/docs/console/api/#api-keys) for the intended workspace.
3. Select **Fetch models**, then search for and select a model. You can also enter the model ID manually. Use the bare OpenCode model ID without a provider prefix.
4. Choose the maximum number of tags the plugin can own per document. Existing tags are retained.
5. Optionally limit processing to selected workspaces. By default, all workspaces are included.
6. Select **Save settings**. You can also enable scheduled processing and rechecks after a page changes.

## How it works

Before classifying, the plugin builds a vocabulary from tags already used in the page's workspace. The selected AI model is instructed to reuse those exact tags whenever they fit and create a new tag only for a concept the workspace does not already describe. This keeps related pages cohesive without mixing terminology from unrelated workspaces. It records which tags it created per user and removes/replaces only those tags on a later pass, preserving manually-added tags. Requests have a two-minute timeout and scheduled work is throttled per user.

Use **Auto tags** in an open Markdown document to tag it immediately, without enabling the schedule. The workspace scope applies to this manual action too.
