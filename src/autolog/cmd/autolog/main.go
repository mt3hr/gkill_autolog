// Command autolog は gkill_autolog の収集・正規化・書き込みを行う CLI。
//
// サブコマンド:
//
//	collect     常駐して操作ログを収集し、Chrome 拡張・Android からの受信も行う
//	tray        collect と同じ収集を、タスクトレイに常駐してウィンドウなしで行う（Windows）
//	screenshot  スクリーンショットを1枚撮影して保存する
//	import      生ログを整理してこの端末の gkill へ取り込む
//	sync        取り込みとファイルの送信を1回のログインで行う（Android の収集アプリが使う）
//	status      生ログの蓄積状況と処理カーソルを表示する
//	version     バージョンを表示する
//
// 同じ cmd/autolog を -H windowsgui で作ったものが autologw.exe（ウィンドウなし）。
// タスクとトレイはそちらを使う。
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/config"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/proclock"
	"github.com/spf13/cobra"
)

// 終了コード。
const (
	exitCodeError = 1
	// exitCodeBusy は、別のプロセスが同じロック（import.lock・collect.lock）を持っていて止めたこと。
	// トレイの「今すぐ取り込む」が「実行中」と出し分けるのに使う。
	exitCodeBusy = 3
)

// version はビルド時に -ldflags "-X main.version=..." で埋める（src/tools/build_go.mjs）。
var version = "dev"

func main() {
	// 何より先にタイムゾーンを決める。
	// Android では Go が time.Local を UTC に固定してしまい、
	// 記録した時刻が PC 側の +09:00 と混ざる。
	if err := config.InitLocalTimezone(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(exitCodeError)
	}

	var home string
	rootCmd := &cobra.Command{
		Use:           "autolog",
		Short:         "gkill 自動操作ログ収集システム",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			config.SetHomeOverride(home)
			prepareOutput(cmd)
		},
	}
	rootCmd.PersistentFlags().StringVar(&home, "home", "",
		"記録の保存先（"+config.EnvHome+" より優先する）。タスクの XML には環境変数を書けないため")

	rootCmd.AddCommand(
		newCollectCmd(),
		newTrayCmd(),
		newImportCmd(),
		newSyncCmd(),
		newScreenshotCmd(),
		newStatusCmd(),
		newVersionCmd(),
		newAutostartCmd(),
		newSetupCmd(),
	)

	if err := rootCmd.ExecuteContext(context.Background()); err != nil {
		fmt.Fprintln(logOutput, "error:", err)
		if errors.Is(err, proclock.ErrBusy) {
			os.Exit(exitCodeBusy)
		}
		os.Exit(exitCodeError)
	}
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "バージョンを表示する",
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintln(cmd.OutOrStdout(), version)
		},
	}
}
