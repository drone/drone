CREATE INDEX IF NOT EXISTS webhooks_repo_id_webhook_id ON webhooks(webhook_repo_id, webhook_id);
CREATE INDEX IF NOT EXISTS webhooks_space_id_webhook_id ON webhooks(webhook_space_id, webhook_id);
