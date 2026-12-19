// Package localgkill は同じ PC に入っている gkill を、gkill 本体に手を入れずに整える。
//
// 使うのは gkill に既にあるものだけ。gkill の DB を直接は読み書きしない。
//   - 起動中の gkill の HTTP API（管理者で入る）: 利用者を作る・パスワードを決める・rep を足す（api.go・link.go）
//   - gkill_server の既存のサブコマンド: 管理者のパスワードを再設定する reset_password と、
//     スクリーンショットを登録する idf（このファイル・screenshots.go）
//
// 管理者のパスワードはインストールのときに1回だけ使い、保存しない。
package localgkill

// 編集前に読む: .claude/skills/autolog-gkill-api/SKILL.md（この領域で必ず守る条件の定義元）

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// callTimeout は gkill_server の1回の呼び出しの上限。
// どちらのサブコマンドも手元のファイルを扱うだけなので、これで足りなければ何かが詰まっている。
const callTimeout = 5 * time.Minute

// Server は同じ PC の gkill_server。
type Server struct {
	// Path は gkill_server.exe の場所。
	Path string
	// Home は gkill のホーム。空なら gkill_server のデフォルトのホーム。
	Home string

	// run はテストで差し替える。nil なら実際に起動する。
	run func(ctx context.Context, path string, args []string) ([]byte, error)
}

// New は Server を作る。
func New(path string, home string) *Server {
	return &Server{Path: strings.TrimSpace(path), Home: strings.TrimSpace(home)}
}

// Call は gkill_server のサブコマンドを呼び、標準出力を返す。
func (s *Server) Call(ctx context.Context, subcommand string, args ...string) ([]byte, error) {
	if s.Path == "" {
		return nil, i18n.Error("LOCAL_SERVER_PATH_MISSING")
	}
	full := append([]string{subcommand}, args...)
	if s.Home != "" {
		full = append(full, "--gkill_home_dir", s.Home)
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	run := s.run
	if run == nil {
		run = runHidden
	}
	out, err := run(ctx, s.Path, full)
	if err != nil {
		return out, i18n.Error("LOCAL_SERVER_CALL_FAILED", "subcommand", subcommand, "err", err)
	}
	return out, nil
}

// ResetPassword は利用者 user のパスワードを無効にし、再設定するためのトークンを返す（gkill_server reset_password）。
//
// 管理者のパスワードを誰も知らない（gkill のクイックインストールは乱数にして捨てる）ときに、
// 管理者へ入るための唯一の出口。gkill が出す「/set_new_password?user_id=…&reset_token=…」の行から読む。
// これを呼ぶと、そのパスワードは set_new_password で再設定するまで使えなくなる。
func (s *Server) ResetPassword(ctx context.Context, user string) (string, error) {
	out, err := s.Call(ctx, "reset_password", user)
	if err != nil {
		return "", err
	}
	token, err := ParseResetToken(out, user)
	if err != nil {
		return "", i18n.Error("LOCAL_RESET_OUTPUT_UNREADABLE", "err", err)
	}
	return token, nil
}

// ParseResetToken は reset_password の出力から利用者 user のトークンを読む。
func ParseResetToken(out []byte, user string) (string, error) {
	for _, line := range nonEmptyLines(out) {
		i := strings.Index(line, "/set_new_password?")
		if i < 0 {
			continue
		}
		query, err := url.ParseQuery(line[i+len("/set_new_password?"):])
		if err != nil {
			continue
		}
		if query.Get("user_id") == user && query.Get("reset_token") != "" {
			return query.Get("reset_token"), nil
		}
	}
	return "", i18n.Error("LOCAL_RESET_TOKEN_MISSING", "user", user)
}

// IDF はフォルダ dir のファイルを gkill に登録する（gkill_server idf）。
// 記録時刻はファイルの mtime になる（autolog-gkill-api）。
func (s *Server) IDF(ctx context.Context, dir string) error {
	_, err := s.Call(ctx, "idf", dir)
	return err
}

func nonEmptyLines(out []byte) []string {
	var lines []string
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		if line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), string(rune(0xfeff)))); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// runHidden はコンソール画面を出さずに起動し、標準出力を返す。失敗したら標準エラーの末尾を添える。
func runHidden(ctx context.Context, path string, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		tail := strings.TrimSpace(lastLines(stderr.String(), 5))
		if tail == "" {
			// gkill のサブコマンドはエラーを標準出力へ書くものがある（idf）。
			tail = strings.TrimSpace(lastLines(stdout.String(), 5))
		}
		if tail != "" {
			return stdout.Bytes(), fmt.Errorf("%w: %s", err, tail)
		}
		return stdout.Bytes(), err
	}
	return stdout.Bytes(), nil
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\r\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
