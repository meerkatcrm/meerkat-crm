-- Per-user setting: whether the MCP endpoint (/api/v1/mcp) answers this user's API
-- tokens. Off unless the user turns it on.
ALTER TABLE users ADD COLUMN mcp_enabled BOOLEAN NOT NULL DEFAULT 0;
