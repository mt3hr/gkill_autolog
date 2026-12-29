package ledger

// 編集前に読む: .claude/skills/autolog-pipeline/SKILL.md（この領域で必ず守る条件の定義元）

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// UploadState は送ったファイルの状態。
type UploadState string

const (
	// UploadDone は gkill が受け取ったと答えた。
	UploadDone UploadState = "done"
	// UploadRejected は gkill がエラーを返した。
	// ファイルは保存されたのに記録の登録だけ失敗していることがあるので、
	// 次に同じ中身のファイルが見つかっても登録済みとみなさない。
	UploadRejected UploadState = "rejected"
)

// UploadKey は送り先。Target は接続先と利用者を合わせた文字列で、接続先を変えたら別のものとして数える。
type UploadKey struct {
	Target  string
	RepName string
	Name    string
}

// Upload は送ったファイル1つの記録。
type Upload struct {
	State UploadState
	// Hash は送った中身の SHA-256。位置情報を、中身が変わった日だけ送り直すのに使う。
	Hash string
	// Points は送った位置情報の点の数。点の減った内容で上書きしないために使う。
	Points int
}

// LoadUpload は記録を返す。無ければ2つ目の戻り値が false。
func (l *Ledger) LoadUpload(ctx context.Context, key UploadKey) (Upload, bool, error) {
	var upload Upload
	err := l.db.QueryRowContext(ctx,
		`SELECT state, hash, points FROM uploaded WHERE target = ? AND rep_name = ? AND name = ?`,
		key.Target, key.RepName, key.Name).Scan(&upload.State, &upload.Hash, &upload.Points)
	if errors.Is(err, sql.ErrNoRows) {
		return Upload{}, false, nil
	}
	if err != nil {
		return Upload{}, false, fmt.Errorf("failed to load upload record of %s: %w", key.Name, err)
	}
	return upload, true, nil
}

// SaveUpload は記録を書く。既にあれば置き換える。
func (l *Ledger) SaveUpload(ctx context.Context, key UploadKey, upload Upload) error {
	_, err := l.db.ExecContext(ctx,
		`INSERT INTO uploaded (target, rep_name, name, state, hash, points, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(target, rep_name, name) DO UPDATE SET
		   state = excluded.state, hash = excluded.hash, points = excluded.points, updated_at = excluded.updated_at`,
		key.Target, key.RepName, key.Name, string(upload.State), upload.Hash, upload.Points, time.Now().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("failed to save upload record of %s: %w", key.Name, err)
	}
	return nil
}
