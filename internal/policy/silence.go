package policy

import (
	"context"
	"database/sql"
	"time"
)

type SilenceStore struct {
	db *sql.DB
}

func NewSilenceStore(db *sql.DB) *SilenceStore {
	return &SilenceStore{db: db}
}

// SetSilence coloca o chat em silêncio por uma duração.
// Se já existir, atualiza o tempo (UPSERT).
func (s *SilenceStore) SetSilence(ctx context.Context, chatJID string, dur time.Duration) error {
	until := time.Now().UTC().Add(dur).Unix()

	_, err := s.db.ExecContext(ctx, `
INSERT INTO chat_silence(chat_jid, until_unix)
VALUES(?, ?)
ON CONFLICT(chat_jid) DO UPDATE SET until_unix=excluded.until_unix
`, chatJID, until)

	return err
}

// IsSilenced verifica se o chat está silenciado.
// Retorna: (silenciado, até quando, erro)
func (s *SilenceStore) IsSilenced(ctx context.Context, chatJID string) (bool, time.Time, error) {
	var untilUnix int64

	err := s.db.QueryRowContext(ctx,
		`SELECT until_unix FROM chat_silence WHERE chat_jid=?`,
		chatJID,
	).Scan(&untilUnix)

	if err == sql.ErrNoRows {
		return false, time.Time{}, nil
	}
	if err != nil {
		return false, time.Time{}, err
	}

	until := time.Unix(untilUnix, 0).UTC()

	return time.Now().UTC().Before(until), until, nil
}
