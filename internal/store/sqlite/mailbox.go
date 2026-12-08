package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/xenycx/rivetpanel/internal/domain"
)

const mailCols = `id, direction, folder, mailbox, from_addr, from_name, to_json, cc_json, reply_to, subject, body_text, body_html,
	snippet, message_id, in_reply_to, thread_key, status, failure, spam, read_at_ms, sent_by, created_at_ms`

func scanMail(sc interface{ Scan(...any) error }, withBody bool) (domain.MailMessage, error) {
	var m domain.MailMessage
	var to, cc string
	var spam int
	err := sc.Scan(&m.ID, &m.Direction, &m.Folder, &m.Mailbox, &m.FromAddr, &m.FromName, &to, &cc, &m.ReplyTo, &m.Subject,
		&m.BodyText, &m.BodyHTML, &m.Snippet, &m.MessageID, &m.InReplyTo, &m.ThreadKey, &m.Status, &m.Failure, &spam, &m.ReadAtMS,
		&m.SentBy, &m.CreatedAtMS)
	if err != nil {
		return m, err
	}
	_ = json.Unmarshal([]byte(to), &m.To)
	_ = json.Unmarshal([]byte(cc), &m.Cc)
	m.Spam = spam == 1
	if !withBody {
		m.BodyText, m.BodyHTML = "", ""
	}
	return m, nil
}

func addrJSON(a []domain.MailAddress) string {
	if a == nil {
		a = []domain.MailAddress{}
	}
	b, _ := json.Marshal(a)
	return string(b)
}

// PutMail stores a message and its attachments. A received message already
// stored (Mailgun retried it) returns domain.ErrConflict.
func (db *DB) PutMail(ctx context.Context, m domain.MailMessage) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		spam := 0
		if m.Spam {
			spam = 1
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO mail_messages (`+mailCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET folder = excluded.folder, status = excluded.status, failure = excluded.failure,
			read_at_ms = excluded.read_at_ms, message_id = excluded.message_id, spam = excluded.spam`,
			m.ID, m.Direction, m.Folder, m.Mailbox, m.FromAddr, m.FromName, addrJSON(m.To), addrJSON(m.Cc), m.ReplyTo, m.Subject,
			m.BodyText, m.BodyHTML, m.Snippet, m.MessageID, m.InReplyTo, m.ThreadKey, m.Status, m.Failure, spam, m.ReadAtMS,
			m.SentBy, m.CreatedAtMS)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return domain.ErrConflict
			}
			return err
		}
		for i, a := range m.Attachments {
			var data any
			if a.Kept {
				data = a.Data
				if a.Data == nil {
					data = []byte{}
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO mail_attachments (id, message_id, name, content_type, size, data, position)
				VALUES (?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, a.ID, m.ID, a.Name, a.ContentType, a.Size, data, i); err != nil {
				return err
			}
		}
		return nil
	})
}

// UpdateMailState changes a message's folder, read time, status and
// provider message id.
func (db *DB) UpdateMailState(ctx context.Context, m domain.MailMessage) error {
	res, err := db.ExecContext(ctx, `UPDATE mail_messages SET folder = ?, read_at_ms = ?, status = ?, failure = ?, message_id = ? WHERE id = ?`,
		m.Folder, m.ReadAtMS, m.Status, m.Failure, m.MessageID, m.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// GetMail returns one message with its body and attachment list (without
// attachment data).
func (db *DB) GetMail(ctx context.Context, id string) (domain.MailMessage, error) {
	m, err := scanMail(db.QueryRowContext(ctx, `SELECT `+mailCols+` FROM mail_messages WHERE id = ?`, id), true)
	if errors.Is(err, sql.ErrNoRows) {
		return m, domain.ErrNotFound
	}
	if err != nil {
		return m, err
	}
	m.Attachments, err = db.mailAttachments(ctx, id)
	return m, err
}

// mailAttachments lists a message's attachments without their content.
func (db *DB) mailAttachments(ctx context.Context, id string) ([]domain.MailAttachment, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, name, content_type, size, data IS NOT NULL, position FROM mail_attachments
		WHERE message_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MailAttachment
	for rows.Next() {
		a := domain.MailAttachment{MessageID: id}
		if err := rows.Scan(&a.ID, &a.Name, &a.ContentType, &a.Size, &a.Kept, &a.Position); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// MailAttachmentData returns one attachment with its content.
func (db *DB) MailAttachmentData(ctx context.Context, messageID, id string) (domain.MailAttachment, error) {
	a := domain.MailAttachment{ID: id, MessageID: messageID}
	err := db.QueryRowContext(ctx, `SELECT name, content_type, size, data, data IS NOT NULL FROM mail_attachments WHERE id = ? AND message_id = ?`,
		id, messageID).Scan(&a.Name, &a.ContentType, &a.Size, &a.Data, &a.Kept)
	if errors.Is(err, sql.ErrNoRows) {
		return a, domain.ErrNotFound
	}
	return a, err
}

// ListMail returns a page of a folder, newest first, without bodies.
func (db *DB) ListMail(ctx context.Context, q domain.MailQuery) ([]domain.MailMessage, error) {
	where := []string{"folder = ?"}
	args := []any{q.Folder}
	if q.Mailbox != "" {
		where, args = append(where, "mailbox = ?"), append(args, q.Mailbox)
	}
	if q.Unread {
		where = append(where, "read_at_ms = 0")
	}
	if q.BeforeMS > 0 {
		where, args = append(where, "created_at_ms < ?"), append(args, q.BeforeMS)
	}
	if s := strings.TrimSpace(q.Search); s != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.ToLower(s)) + "%"
		where = append(where, `(lower(subject) LIKE ? ESCAPE '\' OR lower(from_addr) LIKE ? ESCAPE '\' OR lower(from_name) LIKE ? ESCAPE '\'
			OR lower(to_json) LIKE ? ESCAPE '\' OR lower(body_text) LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like, like, like)
	}
	limit := q.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := db.QueryContext(ctx, `SELECT `+mailCols+` FROM mail_messages WHERE `+strings.Join(where, " AND ")+
		` ORDER BY created_at_ms DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.MailMessage{}
	for rows.Next() {
		m, err := scanMail(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MailThread returns every message of a thread, oldest first, with bodies.
func (db *DB) MailThread(ctx context.Context, key string) ([]domain.MailMessage, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+mailCols+` FROM mail_messages WHERE thread_key = ? ORDER BY created_at_ms LIMIT 200`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MailMessage
	for rows.Next() {
		m, err := scanMail(rows, true)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		if out[i].Attachments, err = db.mailAttachments(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// MailThreadOf finds the thread a Message-Id belongs to ("" when unknown).
func (db *DB) MailThreadOf(ctx context.Context, messageIDs []string) (string, error) {
	for _, id := range messageIDs {
		if id == "" {
			continue
		}
		var key string
		err := db.QueryRowContext(ctx, `SELECT thread_key FROM mail_messages WHERE message_id = ? LIMIT 1`, id).Scan(&key)
		if err == nil {
			return key, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	return "", nil
}

// MailCounts returns the unread count per folder and the total per folder.
func (db *DB) MailCounts(ctx context.Context) (unread, total map[string]int, err error) {
	unread, total = map[string]int{}, map[string]int{}
	rows, err := db.QueryContext(ctx, `SELECT folder, count(*), sum(read_at_ms = 0) FROM mail_messages GROUP BY folder`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f string
		var n, u int
		if err := rows.Scan(&f, &n, &u); err != nil {
			return nil, nil, err
		}
		total[f], unread[f] = n, u
	}
	return unread, total, rows.Err()
}

// DeleteMail removes a message and its attachments.
func (db *DB) DeleteMail(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM mail_messages WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}
