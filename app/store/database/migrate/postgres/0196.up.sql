ALTER TABLE pullreq_reviewer_suggestions
    ADD COLUMN pullreq_reviewer_suggestion_dismissed BOOLEAN NOT NULL DEFAULT FALSE;
