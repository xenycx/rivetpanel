-- Mailbox (1.25.0): email received through Mailgun routes for the panel's
-- mailbox addresses, and the replies and messages sent from the panel.
-- Additive: no existing table changes. System email (password resets,
-- notifications) is never stored here.

CREATE TABLE mail_messages (
    id              TEXT PRIMARY KEY,
    direction       TEXT NOT NULL CHECK (direction IN ('in', 'out')),
    folder          TEXT NOT NULL CHECK (folder IN ('inbox', 'sent', 'archive', 'spam')),
    mailbox         TEXT NOT NULL CHECK (length(mailbox) BETWEEN 3 AND 254), -- our address it was sent to or from
    from_addr       TEXT NOT NULL CHECK (length(from_addr) <= 254),
    from_name       TEXT NOT NULL DEFAULT '' CHECK (length(from_name) <= 200),
    to_json         TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(to_json)),
    cc_json         TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(cc_json)),
    reply_to        TEXT NOT NULL DEFAULT '' CHECK (length(reply_to) <= 254),
    subject         TEXT NOT NULL DEFAULT '' CHECK (length(subject) <= 1000),
    body_text       TEXT NOT NULL DEFAULT '' CHECK (length(body_text) <= 1048576),
    body_html       TEXT NOT NULL DEFAULT '' CHECK (length(body_html) <= 2097152),
    snippet         TEXT NOT NULL DEFAULT '' CHECK (length(snippet) <= 300),
    message_id      TEXT NOT NULL DEFAULT '' CHECK (length(message_id) <= 1000),
    in_reply_to     TEXT NOT NULL DEFAULT '' CHECK (length(in_reply_to) <= 1000),
    thread_key      TEXT NOT NULL CHECK (length(thread_key) <= 1000),
    status          TEXT NOT NULL DEFAULT 'received' CHECK (status IN ('received', 'sent', 'failed')),
    failure         TEXT NOT NULL DEFAULT '' CHECK (length(failure) <= 500),
    spam            INTEGER NOT NULL DEFAULT 0 CHECK (spam IN (0, 1)),
    read_at_ms      INTEGER NOT NULL DEFAULT 0,
    sent_by         TEXT NOT NULL DEFAULT '',
    created_at_ms   INTEGER NOT NULL
);
CREATE INDEX mail_messages_folder ON mail_messages (folder, created_at_ms DESC);
CREATE INDEX mail_messages_thread ON mail_messages (thread_key, created_at_ms);
-- A message Mailgun retries is stored once.
CREATE UNIQUE INDEX mail_messages_received ON mail_messages (message_id, mailbox) WHERE direction = 'in' AND message_id <> '';

-- Attachments of received messages, kept up to a size limit.
CREATE TABLE mail_attachments (
    id          TEXT PRIMARY KEY,
    message_id  TEXT NOT NULL REFERENCES mail_messages (id) ON DELETE CASCADE,
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 255),
    content_type TEXT NOT NULL DEFAULT 'application/octet-stream' CHECK (length(content_type) <= 200),
    size        INTEGER NOT NULL CHECK (size >= 0),
    data        BLOB, -- NULL: too large to keep, listed by name only
    position    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX mail_attachments_message ON mail_attachments (message_id, position);
