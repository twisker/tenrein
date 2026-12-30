// Package store persists node state in SQLite (pure Go, no cgo): state
// history (FR-STATE-08) and the append-only audit log (FR-SEC-08).
package store

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

// Store wraps the database and the audit JSONL file.
type Store struct {
	db      *sql.DB
	auditMu sync.Mutex
	audit   *os.File
}

const schema = `
CREATE TABLE IF NOT EXISTS state_history (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  instance_id TEXT NOT NULL,
  status      TEXT NOT NULL,
  source      TEXT NOT NULL,
  reason      TEXT,
  at          INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_hist_inst ON state_history(instance_id, at);
CREATE TABLE IF NOT EXISTS audit (
  id      INTEGER PRIMARY KEY AUTOINCREMENT,
  at      INTEGER NOT NULL,
  cert_id TEXT NOT NULL,
  verb    TEXT NOT NULL,
  target  TEXT NOT NULL,
  args    TEXT,
  result  TEXT NOT NULL,
  error   TEXT
);
-- The audit table is append-only.
CREATE TRIGGER IF NOT EXISTS audit_no_update BEFORE UPDATE ON audit BEGIN SELECT RAISE(ABORT, 'audit is append-only'); END;
CREATE TRIGGER IF NOT EXISTS audit_no_delete BEFORE DELETE ON audit BEGIN SELECT RAISE(ABORT, 'audit is append-only'); END;
CREATE TABLE IF NOT EXISTS instances (
  id         TEXT PRIMARY KEY,
  data       TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);
`

// Open opens (creating if needed) the database at dbPath and the audit log
// at auditPath.
func Open(dbPath, auditPath string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	_ = os.Chmod(dbPath, 0o600)
	s := &Store{db: db}
	if auditPath != "" {
		f, err := os.OpenFile(auditPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			db.Close()
			return nil, err
		}
		s.audit = f
	}
	return s, nil
}

// Close closes the store.
func (s *Store) Close() error {
	if s.audit != nil {
		s.audit.Close()
	}
	return s.db.Close()
}

// AddHistory records a state transition.
func (s *Store) AddHistory(instanceID string, r state.Report) error {
	_, err := s.db.Exec(`INSERT INTO state_history(instance_id,status,source,reason,at) VALUES(?,?,?,?,?)`,
		instanceID, string(r.Status), string(r.Source), r.Reason, r.At.UnixMilli())
	return err
}

// History returns the most recent transitions for an instance, newest first.
func (s *Store) History(instanceID string, limit int) ([]proto.HistoryEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT status,source,COALESCE(reason,''),at FROM state_history WHERE instance_id=? ORDER BY at DESC, id DESC LIMIT ?`, instanceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []proto.HistoryEntry
	for rows.Next() {
		var e proto.HistoryEntry
		var st, src string
		var at int64
		if err := rows.Scan(&st, &src, &e.Reason, &at); err != nil {
			return nil, err
		}
		e.InstanceID = instanceID
		e.Status, e.Source, e.At = state.Status(st), state.Source(src), time.UnixMilli(at)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Prune deletes history older than keep (audit is never pruned).
func (s *Store) Prune(keep time.Duration) error {
	cut := time.Now().Add(-keep).UnixMilli()
	if _, err := s.db.Exec(`DELETE FROM state_history WHERE at < ?`, cut); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM instances WHERE updated_at < ?`, cut)
	return err
}

// Audit appends an audit record to both the table and the JSONL file.
func (s *Store) Audit(e proto.AuditEntry) error {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	_, err := s.db.Exec(`INSERT INTO audit(at,cert_id,verb,target,args,result,error) VALUES(?,?,?,?,?,?,?)`,
		e.At.UnixMilli(), e.CertID, e.Verb, e.Target, e.Args, e.Result, e.Error)
	if s.audit != nil {
		s.auditMu.Lock()
		b, _ := json.Marshal(e)
		_, _ = s.audit.Write(append(b, '\n'))
		s.auditMu.Unlock()
	}
	return err
}

// AuditQuery returns recent audit entries, newest first.
func (s *Store) AuditQuery(limit int) ([]proto.AuditEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT at,cert_id,verb,target,COALESCE(args,''),result,COALESCE(error,'') FROM audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []proto.AuditEntry
	for rows.Next() {
		var e proto.AuditEntry
		var at int64
		if err := rows.Scan(&at, &e.CertID, &e.Verb, &e.Target, &e.Args, &e.Result, &e.Error); err != nil {
			return nil, err
		}
		e.At = time.UnixMilli(at)
		out = append(out, e)
	}
	return out, rows.Err()
}

// SaveInstance persists the last known view of an instance.
func (s *Store) SaveInstance(in *proto.Instance) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO instances(id,data,updated_at) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data, updated_at=excluded.updated_at`,
		in.ID, string(b), time.Now().UnixMilli())
	return err
}

// LoadInstances returns persisted instances updated after since.
func (s *Store) LoadInstances(since time.Time) ([]*proto.Instance, error) {
	rows, err := s.db.Query(`SELECT data FROM instances WHERE updated_at >= ?`, since.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*proto.Instance
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var in proto.Instance
		if json.Unmarshal([]byte(data), &in) == nil {
			out = append(out, &in)
		}
	}
	return out, rows.Err()
}
