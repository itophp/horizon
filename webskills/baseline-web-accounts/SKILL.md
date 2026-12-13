---
name: baseline-web-accounts
description: Inspect the connected Baseline accounts page through its authorized baseline-web MCP tools when available. Use for read-only account inspection. Excludes changes and bulk data extraction.
---

Use `baseline_page_context` to verify that `/accounts` is available before navigating. After `baseline_navigate`, check the active route and refresh `tools/list` when the page mounts. Check for a completed load. A failed tool call gives no evidence of an empty result.

Use only the account tools actually listed for this connection, following their current input schemas.

- If `baseline_accounts_filter` is present, apply the requested filter and check the visible results. A count alone cannot identify a specific account.
- If `baseline_accounts_details` is present, use a single visible, authorized account selected by the user. Check the read-only dialog without enumerating IDs or requesting hidden fields, passwords or credentials.

If the tool is absent or access is denied, report the unavailable step. Never use a broader query to bypass it. Account edits, deletion, membership changes, permission changes and submissions are outside this skill.
