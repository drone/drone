ALTER TABLE pullreq_reviewer_suggestions
    ADD COLUMN pullreq_reviewer_suggestion_source TEXT,
    ADD COLUMN pullreq_reviewer_suggestion_stale BOOLEAN NOT NULL DEFAULT FALSE;
