package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func OpenSQLite(dbPath string) (*sql.DB, error) {
	_ = os.MkdirAll(filepath.Dir(dbPath), 0o755)

	// modernc.org/sqlite driver usa "sqlite" como driverName
	// WAL + busy_timeout ajudam estabilidade em notebook (lock e energia).
	dsn := fmt.Sprintf(
		"file:%s?_pragma=foreign_keys(ON)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)",
		dbPath,
	)

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(1) // SQLite gosta de 1 conexão em apps simples/embarcados
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func Migrate(db *sql.DB) error {
	// Tabela para modo silêncio (intervenção humana)
	_, err := db.Exec(`
CREATE TABLE IF NOT EXISTS chat_silence (
  chat_jid   TEXT PRIMARY KEY,
  until_unix INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS message_log (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  chat_jid   TEXT NOT NULL,
  sender     TEXT NOT NULL,
  direction  TEXT NOT NULL, -- "in" | "out"
  body       TEXT NOT NULL,
  ts_unix    INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_message_log_chat_ts ON message_log(chat_jid, ts_unix);
`)
	return err
}

func LogMessage(db *sql.DB, chatJID, sender, direction, body string, ts time.Time) {
	// Log é “best effort”: falhou, não derruba o bot.
	_, _ = db.Exec(`INSERT INTO message_log(chat_jid, sender, direction, body, ts_unix) VALUES(?,?,?,?,?)`,
		chatJID, sender, direction, body, ts.Unix(),
	)
}
