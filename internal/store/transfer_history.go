package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"ding-ssh/internal/models"
)

const transferLimit = 200

// Only these fields may cross the storage boundary. Do not persist server
// configuration, credentials, or the file contents with the task.
type TransferRecord struct {
	models.SFTPSkips
	ID             string  `json:"id"`
	Endpoint       string  `json:"endpoint,omitempty"`
	IsDir          bool    `json:"isDir,omitempty"`
	Direction      string  `json:"direction"`
	Name           string  `json:"name"`
	Size           int64   `json:"size"`
	Transferred    int64   `json:"transferred"`
	StartedAt      int64   `json:"startedAt"`
	FinishedAt     int64   `json:"finishedAt"`
	DurationMS     int64   `json:"durationMs"`
	AvgBytesPerSec float64 `json:"avgBytesPerSec"`
	ServerName     string  `json:"serverName"`
	Host           string  `json:"host"`
	RemotePath     string  `json:"remotePath"`
	LocalPath      string  `json:"localPath"`
	Status         string  `json:"status"`
	Error          string  `json:"error"`
}

type TransferHistory struct {
	Revision int64            `json:"revision"`
	Records  []TransferRecord `json:"records"`
}

// The revision and the rows come from the same snapshot. A focus check
// with an unchanged revision never needs to marshal the entire history.
func ReadTransferHistory(db *sql.DB, since int64) (TransferHistory, error) {
	var h TransferHistory
	tx, err := db.Begin()
	if err != nil {
		return h, err
	}
	defer tx.Rollback()
	err = tx.QueryRow("SELECT revision FROM transfer_history_state").Scan(&h.Revision)
	if err != nil || h.Revision == since {
		return h, err
	}
	rows, err := tx.Query("SELECT record FROM transfer_history ORDER BY finished_at DESC, rowid DESC")
	if err != nil {
		return h, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var record TransferRecord
		if err := rows.Scan(&raw); err != nil {
			return h, err
		}
		if err := json.Unmarshal(raw, &record); err != nil {
			return h, err
		}
		h.Records = append(h.Records, record)
	}
	return h, rows.Err()
}

// Each window submits only a delta. Acquire the SQLite writer lock before
// checking the legacy migration marker, even when two windows start together.
func UpdateTransferHistory(db *sql.DB, action, id string, records []TransferRecord) (int64, error) {
	return updateTransferHistory(db, action, id, records, false)
}

// Commit completion and retire the resumable job in one transaction. A crash
// cannot resurrect a completed transfer as an interrupted job.
func FinishFileJob(db *sql.DB, record TransferRecord) (int64, error) {
	return updateTransferHistory(db, "add", record.ID, []TransferRecord{record}, true)
}

func updateTransferHistory(db *sql.DB, action, id string, records []TransferRecord, finished bool) (int64, error) {
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var revision int64
	update := "UPDATE transfer_history_state SET revision=revision+1"
	switch action {
	case "import":
		update += ", imported=1 WHERE imported=0"
	case "clear", "remove":
		update += ", imported=1"
	case "add":
		if len(records) != 1 {
			return 0, errors.New("需要一条传输记录")
		}
	default:
		return 0, errors.New("未知的历史记录操作")
	}
	err = tx.QueryRow(update + " RETURNING revision").Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	switch action {
	case "clear":
		_, err = tx.Exec("DELETE FROM transfer_history")
	case "remove":
		_, err = tx.Exec("DELETE FROM transfer_history WHERE task_id=?", id)
	default:
		for i := min(transferLimit, len(records)) - 1; i >= 0; i-- {
			r := records[i]
			if r.ID == "" || r.Name == "" {
				return 0, errors.New("无效的传输记录")
			}
			raw, err := json.Marshal(r)
			if err != nil {
				return 0, err
			}
			if _, err = tx.Exec("INSERT INTO transfer_history(task_id,finished_at,record) VALUES(?,?,?) ON CONFLICT(task_id) DO NOTHING", r.ID, r.FinishedAt, string(raw)); err != nil {
				return 0, err
			}
		}
		_, err = tx.Exec("DELETE FROM transfer_history WHERE rowid IN (SELECT rowid FROM transfer_history ORDER BY finished_at DESC, rowid DESC LIMIT -1 OFFSET ?)", transferLimit)
	}
	if err != nil {
		return 0, err
	}
	if finished {
		if _, err := tx.Exec("DELETE FROM file_jobs WHERE task_id=?", id); err != nil {
			return 0, err
		}
	}
	return revision, tx.Commit()
}
