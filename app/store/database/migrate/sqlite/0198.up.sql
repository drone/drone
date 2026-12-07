ALTER TABLE webhook_executions ADD COLUMN webhook_execution_retriggered_by INTEGER REFERENCES principals(principal_id) ON DELETE SET NULL;
