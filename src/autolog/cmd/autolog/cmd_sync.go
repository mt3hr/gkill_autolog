package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/gkillclient"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/ledger"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/proclock"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/upload"
	"github.com/spf13/cobra"
)

// sync が失敗したときの理由の分類。収集アプリが案内を出し分けるのに使う（文言ではなくこの値を見る）。
const (
	syncErrorConfig  = "config"  // 設定が足りない・正しくない
	syncErrorConnect = "connect" // gkill につながらない
	syncErrorCert    = "cert"    // 証明書を確かめられない
	syncErrorLogin   = "login"   // ログインを断られた
	syncErrorBusy    = "busy"    // 別の取り込みが動いている
	syncErrorPartial = "partial" // 一部だけ書き込めなかった（次回やり直す）
	syncErrorOther   = "other"
)

// syncResult は sync の結果。標準出力へ JSON 1行で書く。収集アプリ（GkillSync.kt）が読む。
type syncResult struct {
	OK bool `json:"ok"`
	// Written は新しく書き込んだ操作記録の件数、Failed は書き込めなかった件数。
	Written int `json:"written"`
	Failed  int `json:"failed"`
	// Uploads はファイルの種類ごとの結果。
	Uploads []upload.Result `json:"uploads,omitempty"`
	// Reps は sync check で返す rep の一覧。
	Reps []syncRep `json:"reps,omitempty"`
	// ErrorKind は失敗の分類、Error は利用者に見せる理由。
	ErrorKind string `json:"error_kind,omitempty"`
	Error     string `json:"error,omitempty"`
	// CertSHA256 は、確かめられなかった証明書のフィンガープリント。アプリが確認画面に出す。
	CertSHA256 string `json:"cert_sha256,omitempty"`
}

// syncRep はファイルの送り先に選べる rep。
type syncRep struct {
	Type       string `json:"type"`
	Name       string `json:"name"`
	UseToWrite bool   `json:"use_to_write"`
}

func newSyncCmd() *cobra.Command {
	var (
		uploads   string
		logLevel  string
		timeLimit time.Duration
	)

	cmd := &cobra.Command{
		Use:   "sync",
		Short: "取り込みとファイルの送信を1回のログインで行う（Android の収集アプリが使う）",
		Long: "生ログの取り込み（import --until-now と同じ）と、スクリーンショット・音声・写真・位置情報の送信を、\n" +
			"1つのプロセス・1回のログインで行う。gkill はログインを IP ごとに 15 分で 10 回までしか受け付けないため。\n" +
			"結果は標準出力へ JSON 1行で書く。経過は標準エラーへ書く。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			started := time.Now()
			result, err := runSync(cmd, logLevel, uploads, started, timeLimit)
			return finishSync(cmd.OutOrStdout(), result, err)
		},
	}
	cmd.Flags().StringVar(&uploads, "uploads", "",
		`送るファイルの種類。[{"kind":"screenshot","dir":"…","rep":"…"}] の JSON。kind が gps のものは GPX として送る`)
	cmd.Flags().DurationVar(&timeLimit, "time-limit", 0, "これを過ぎたら新しいファイルを送り始めず、残りを次回に回す。0 なら制限しない")
	cmd.PersistentFlags().StringVar(&logLevel, "log", "info", "ログレベル (debug, info, warn, error)")

	cmd.AddCommand(&cobra.Command{
		Use:   "check",
		Short: "gkill へログインできるかを確かめ、送り先に選べる rep を返す（書き込まない）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := runSyncCheck(cmd.Context(), logLevel)
			return finishSync(cmd.OutOrStdout(), result, err)
		},
	})
	return cmd
}

// finishSync は結果を JSON 1行で書く。失敗していればエラーも返す（終了コードに反映する）。
func finishSync(out io.Writer, result *syncResult, err error) error {
	if result == nil {
		result = &syncResult{}
	}
	if err != nil {
		result.ErrorKind = syncErrorKind(err)
		result.Error = err.Error()
		result.CertSHA256 = rejectedCertSHA256(err)
	}
	result.OK = err == nil
	return errors.Join(err, json.NewEncoder(out).Encode(result))
}

// syncErrorKind はエラーを分類する。
func syncErrorKind(err error) string {
	var (
		classified *syncError
		apiError   *gkillclient.APIError
		mismatch   *gkillclient.CertMismatchError
		certError  *tls.CertificateVerificationError
	)
	switch {
	case errors.As(err, &classified):
		return classified.kind
	case errors.Is(err, proclock.ErrBusy):
		return syncErrorBusy
	case errors.As(err, &mismatch), errors.As(err, &certError):
		return syncErrorCert
	case errors.As(err, &apiError):
		return syncErrorLogin
	case gkillclient.IsConnectError(err):
		return syncErrorConnect
	default:
		return syncErrorOther
	}
}

// rejectedCertSHA256 は、確かめられなかった証明書のフィンガープリントを返す。証明書の失敗でなければ空。
func rejectedCertSHA256(err error) string {
	var (
		mismatch  *gkillclient.CertMismatchError
		certError *tls.CertificateVerificationError
	)
	switch {
	case errors.As(err, &mismatch):
		return mismatch.Actual
	case errors.As(err, &certError) && len(certError.UnverifiedCertificates) > 0:
		sum := sha256.Sum256(certError.UnverifiedCertificates[0].Raw)
		return hex.EncodeToString(sum[:])
	default:
		return ""
	}
}

// syncError は分類を付けたエラー。
type syncError struct {
	kind string
	err  error
}

func (e *syncError) Error() string { return e.err.Error() }
func (e *syncError) Unwrap() error { return e.err }

// openSync は設定を読み、gkill への接続を作る（まだログインしない）。
func openSync(logLevel string) (*config.Config, *slog.Logger, *gkillclient.Client, error) {
	cfg, err := loadImportConfig()
	if err != nil {
		return nil, nil, nil, &syncError{syncErrorConfig, err}
	}
	logger, err := newLogger(logLevel)
	if err != nil {
		return nil, nil, nil, &syncError{syncErrorConfig, err}
	}
	client, err := newClientForSync(cfg)
	if err != nil {
		return nil, nil, nil, &syncError{syncErrorConfig, err}
	}
	return cfg, logger, client, nil
}

func runSyncCheck(ctx context.Context, logLevel string) (*syncResult, error) {
	_, _, client, err := openSync(logLevel)
	if err != nil {
		return nil, err
	}
	if err := client.Login(ctx); err != nil {
		return nil, err
	}
	reps, err := uploadableReps(ctx, client)
	if err != nil {
		return nil, err
	}
	return &syncResult{Reps: reps}, nil
}

// uploadableReps はファイルの送り先に選べる rep を返す。
// 複数のフォルダに一致する書き方（*）の rep は、送り先が1つに決まらないので除く。
func uploadableReps(ctx context.Context, client *gkillclient.Client) ([]syncRep, error) {
	repositories, err := client.Repositories(ctx)
	if err != nil {
		return nil, err
	}
	reps := []syncRep{}
	for _, repository := range repositories {
		if repository.Type != gkillclient.RepTypeDirectory && repository.Type != gkillclient.RepTypeGPSLog {
			continue
		}
		if !repository.IsEnable || repository.RepName == "" || strings.ContainsAny(repository.RepName, "*?[") {
			continue
		}
		reps = append(reps, syncRep{Type: repository.Type, Name: repository.RepName, UseToWrite: repository.UseToWrite})
	}
	return reps, nil
}

func runSync(cmd *cobra.Command, logLevel, uploads string, started time.Time, timeLimit time.Duration) (*syncResult, error) {
	ctx := cmd.Context()

	var sources []upload.Source
	if uploads != "" {
		if err := json.Unmarshal([]byte(uploads), &sources); err != nil {
			return nil, &syncError{syncErrorConfig, i18n.Error("SYNC_UPLOADS_INVALID", "err", err)}
		}
	}

	cfg, logger, client, err := openSync(logLevel)
	if err != nil {
		return nil, err
	}

	// 同じファイルを2つのプロセスが同時に送ると二重に登録される。
	// ログインより先に確かめて、動けないときにログインの回数（IP ごとに 15 分で 10 回）を使わない。
	lock, err := proclock.Acquire(filepath.Join(cfg.Home, "sync.lock"))
	if errors.Is(err, proclock.ErrBusy) {
		return nil, i18n.Error("IMPORT_BUSY", "err", err)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = lock.Release() }()

	if err := client.Login(ctx); err != nil {
		return nil, err
	}

	stats, err := runImport(ctx, cfg, logger, cmd.ErrOrStderr(), importOptions{
		untilNow: true,
		resolve:  singleClientResolver(cfg, client, logger),
	})
	if err != nil {
		return nil, err
	}
	result := &syncResult{Written: stats.Written, Failed: stats.Failed}

	if len(sources) > 0 {
		result.Uploads, err = runUploads(ctx, cfg, logger, client, sources, started, timeLimit)
		if err != nil {
			return result, err
		}
	}

	failed := result.Failed
	for _, uploaded := range result.Uploads {
		failed += uploaded.Failed
	}
	if failed > 0 {
		return result, &syncError{syncErrorPartial, i18n.Error("SYNC_PARTIAL", "count", failed)}
	}
	return result, nil
}

func runUploads(ctx context.Context, cfg *config.Config, logger *slog.Logger, client *gkillclient.Client,
	sources []upload.Source, started time.Time, timeLimit time.Duration) ([]upload.Result, error) {
	reps, err := uploadableReps(ctx, client)
	if err != nil {
		return nil, err
	}

	ledgerDB, err := ledger.Open(cfg.LedgerDBPath())
	if err != nil {
		return nil, err
	}
	defer ledgerDB.Close()

	uploader := &upload.Uploader{
		Client: client,
		Ledger: ledgerDB,
		Target: cfg.GkillBaseURL + " " + client.User(),
		Logger: logger,
		Now:    time.Now,
	}
	if timeLimit > 0 {
		uploader.Deadline = started.Add(timeLimit)
	}

	results := make([]upload.Result, 0, len(sources))
	for _, source := range sources {
		if !hasRep(reps, source) {
			// 送ってから断られると、大きなファイルを毎回送り直すことになる。先に確かめて止める。
			results = append(results, upload.Result{
				Kind: source.Kind, Failed: 1,
				Error: i18n.M("UPLOAD_REP_NOT_FOUND", "rep", source.Rep),
			})
			continue
		}
		results = append(results, uploader.Run(ctx, []upload.Source{source})...)
	}
	return results, nil
}

// hasRep は送り先の rep が、種類の合った rep として登録されているかを返す。
func hasRep(reps []syncRep, source upload.Source) bool {
	wantType := gkillclient.RepTypeDirectory
	if source.Kind == upload.KindGPS {
		wantType = gkillclient.RepTypeGPSLog
	}
	for _, rep := range reps {
		if rep.Type == wantType && rep.Name == source.Rep {
			return true
		}
	}
	return false
}
