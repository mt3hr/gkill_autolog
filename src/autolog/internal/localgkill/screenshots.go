package localgkill

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// screenshotSettle は書き終わったとみなすまでの時間。撮影は一時ファイルへ書いてから名前を変え、
// その後で mtime を撮影時刻へ合わせる（shot.go）。その間のファイルを転送しない。
const screenshotSettle = time.Minute

// MoveScreenshots は撮りためたスクリーンショット（srcDir の *.webp）を、gkill が読むフォルダ dstDir の
// 「YYYY-MM」の下へ転送する。転送した件数を返す。
//
// mtime は撮影時刻のまま保つ。gkill の IDF は mtime を記録時刻にするので、変わると別の時刻の記録になる。
// 同じ名前のファイルが既にあり、大きさも同じなら転送し終えたものとして元を消す（途中で止まった後の再実行）。
func MoveScreenshots(srcDir string, dstDir string, now time.Time) (int, error) {
	entries, err := os.ReadDir(srcDir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, i18n.Error("LOCAL_SCREENSHOT_SRC_READ_FAILED", "path", srcDir, "err", err)
	}
	moved := 0
	var errs []error
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".webp") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if now.Sub(info.ModTime()) < screenshotSettle {
			continue
		}
		src := filepath.Join(srcDir, entry.Name())
		dir := filepath.Join(dstDir, info.ModTime().Format("2006-01"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := moveFile(src, filepath.Join(dir, entry.Name()), info); err != nil {
			errs = append(errs, err)
			continue
		}
		moved++
	}
	return moved, errors.Join(errs...)
}

func moveFile(src string, dst string, info os.FileInfo) error {
	if existing, err := os.Stat(dst); err == nil {
		if existing.Size() == info.Size() {
			return os.Remove(src)
		}
		return i18n.Error("LOCAL_SCREENSHOT_DST_CONFLICT", "path", dst)
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// ドライブをまたぐと名前の変更では移せない。コピーしてから消す。
	if err := copyFile(src, dst+".tmp"); err != nil {
		_ = os.Remove(dst + ".tmp")
		return err
	}
	if err := os.Chtimes(dst+".tmp", info.ModTime(), info.ModTime()); err != nil {
		_ = os.Remove(dst + ".tmp")
		return err
	}
	if err := os.Rename(dst+".tmp", dst); err != nil {
		_ = os.Remove(dst + ".tmp")
		return err
	}
	return os.Remove(src)
}

func copyFile(src string, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// ImportScreenshots はスクリーンショットを転送し、gkill に登録する（gkill_server idf）。
// 転送したものが無くても idf は呼ぶ（前回の登録が途中で止まっていたら、ここで済ませる）。
func (s *Server) ImportScreenshots(ctx context.Context, srcDir string, dstDir string, now time.Time) (int, error) {
	if dstDir == "" {
		return 0, i18n.Error("LOCAL_SCREENSHOT_DST_MISSING")
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return 0, i18n.Error("LOCAL_SCREENSHOT_DST_CREATE_FAILED", "path", dstDir, "err", err)
	}
	moved, moveErr := MoveScreenshots(srcDir, dstDir, now)
	if err := s.IDF(ctx, dstDir); err != nil {
		return moved, errors.Join(moveErr, err)
	}
	return moved, moveErr
}
