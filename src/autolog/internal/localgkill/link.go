package localgkill

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// AutoRep は端末別の利用者が書く rep と、デフォルトの利用者に見せるときの名前。
type AutoRep struct {
	// Type は gkill の rep の種別。
	Type string
	// GkillFile は gkill が利用者を作るときに置くファイルの名前（do_initialize）。
	GkillFile string
	// Prefix は rep の名前の先頭。ファイル名を「<Prefix>_<端末名>.db」にして、rep の名前をそれにする
	// （gkill は rep の名前をファイル名から付けるため）。手動で入れていた頃の形「Auto<種別>_<端末名>_*」に合わせる。
	Prefix string
}

// AutoReps は autolog が書く種別（gkillclient が呼ぶ add_timeis・add_urlog・add_kmemo・add_tag）。
var AutoReps = []AutoRep{
	{Type: "timeis", GkillFile: "TimeIs.db", Prefix: "AutoTimeIs"},
	{Type: "urlog", GkillFile: "URLog.db", Prefix: "AutoURLog"},
	{Type: "kmemo", GkillFile: "Kmemo.db", Prefix: "AutoKmemo"},
	{Type: "tag", GkillFile: "Tag.db", Prefix: "AutoTag"},
}

// ScreenshotRepPrefix はスクリーンショットのフォルダの rep の名前の先頭。
const ScreenshotRepPrefix = "AutoScreenshot"

// defaultPrefixSuffix はプレフィックスを決めていないときにデフォルトの利用者の ID へ付ける部分（手動で入れていた頃の形 <利用者>_auto_<端末名>）。
const defaultPrefixSuffix = "_auto_"

// userIDPattern は gkill が受け付ける利用者 ID（dao/account の userIDPattern と同じ）。
var userIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// LinkAPI は Link が使う管理者の API（*Admin）。テストで差し替える。
type LinkAPI interface {
	ServerConfig(ctx context.Context) (*ServerConfig, error)
	AddUser(ctx context.Context, user string) error
	ResetToken(ctx context.Context, user string) (string, error)
	SetNewPassword(ctx context.Context, user string, token string, passwordSHA256 string) error
	UpdateUserReps(ctx context.Context, user string, reps []*Repository) error
}

// LinkRequest は端末別の利用者を整える依頼。
type LinkRequest struct {
	Device string
	// UserPrefix は端末別の利用者のプレフィックス（利用者 ID は <プレフィックス><端末名>）。空なら「<デフォルトの利用者>_auto_」。
	UserPrefix string
	// MainUser は記録を読み取り専用で見せる利用者。空なら DefaultMainUser で決める。
	MainUser string
	// ResetPassword は、利用者が既にいてもパスワードを再設定するか（autolog の手元にパスワードが無いとき）。
	ResetPassword bool
	// GkillHome は同じ PC の gkill のホーム。gkill は rep の場所を「$GKILL_HOME/datas/…」の形で持ち、
	// 使うときに自分のホームで展開する。autolog のプロセスには GKILL_HOME が無いので、ファイルを見る前にこれで展開する。
	// 空なら gkill のデフォルトのホーム（利用者のホームの gkill）。
	GkillHome string

	// NewPassword はテストで差し替える。nil なら乱数。
	NewPassword func() (string, error)
	// NewID は rep の ID。テストで差し替える。nil なら乱数の UUID。
	NewID func() string
}

// LinkResult は Link の結果。
type LinkResult struct {
	UserPrefix string
	AutoUser   string
	MainUser   string
	// Created は端末別の利用者をこの呼び出しで作ったか。
	Created bool
	// PasswordSHA256 はパスワードを決めたときだけ入る。
	PasswordSHA256 string
	// ScreenshotDir はスクリーンショットを置くフォルダ（デフォルトの利用者の rep が指す）。
	ScreenshotDir string
	// Notes は画面とログに出す、したこと・しなかったこと。
	Notes []string
}

// Link は端末別の利用者を用意し、デフォルトの利用者から読み取り専用で見えるようにする。何度実行しても同じ結果になる。
//
// 順序:
//  1. 端末別の利用者が無ければ作る（gkill がデフォルトの rep と空のファイルを作る）
//  2. autolog が書く4種別の書き込み先を「Auto<種別>_<端末名>.db」へ付け替える。
//     付け替えるのは gkill が作ったまま空のファイルだけ。中身があるもの・手動で設定したものには触らない
//  3. 作ったか、頼まれたらパスワードを決める
//  4. デフォルトの利用者に、同じファイルを指す読み取り専用の rep と、スクリーンショットのフォルダの rep を足す。
//     update_user_reps は全件置換なので、今の rep を読んでから足す。既にある rep は消さない。
//     同じファイルを指す rep（パターンに一致するものを含む）が既にあれば足さない（二重に見えるため）
func Link(ctx context.Context, api LinkAPI, req LinkRequest) (LinkResult, error) {
	var result LinkResult
	device := strings.TrimSpace(req.Device)
	if device == "" || !userIDPattern.MatchString(req.UserPrefix+device) {
		return result, i18n.Error("LOCAL_DEVICE_NOT_USER_ID", "device", strconv.Quote(device))
	}

	sc, err := api.ServerConfig(ctx)
	if err != nil {
		return result, err
	}

	// デフォルトの利用者
	result.MainUser = strings.TrimSpace(req.MainUser)
	if result.MainUser == "" {
		result.MainUser = DefaultMainUser(sc.Accounts, req.UserPrefix)
		if result.MainUser == "" {
			return result, i18n.Error("LOCAL_MAIN_USER_AMBIGUOUS")
		}
	}
	main := findAccount(sc.Accounts, result.MainUser)
	switch {
	case main == nil:
		return result, i18n.Error("LOCAL_MAIN_USER_NOT_FOUND", "user", result.MainUser)
	case main.IsAdmin || !main.IsEnable:
		return result, i18n.Error("LOCAL_MAIN_USER_UNUSABLE", "user", result.MainUser)
	}
	result.UserPrefix = req.UserPrefix
	if result.UserPrefix == "" {
		result.UserPrefix = result.MainUser + defaultPrefixSuffix
	}
	result.AutoUser = result.UserPrefix + device
	if !userIDPattern.MatchString(result.AutoUser) || strings.Contains(result.AutoUser, "..") {
		return result, i18n.Error("LOCAL_AUTO_USER_INVALID", "user", strconv.Quote(result.AutoUser))
	}
	if result.MainUser == result.AutoUser {
		return result, i18n.Error("LOCAL_MAIN_USER_IS_AUTO_USER", "user", result.MainUser)
	}

	// 1. 端末別の利用者
	auto := findAccount(sc.Accounts, result.AutoUser)
	if auto == nil {
		if err := api.AddUser(ctx, result.AutoUser); err != nil {
			return result, i18n.Error("LOCAL_AUTO_USER_CREATE_FAILED", "user", result.AutoUser, "err", err)
		}
		result.Created = true
		result.Notes = append(result.Notes, i18n.M("LOCAL_NOTE_AUTO_USER_CREATED", "user", result.AutoUser))
		if sc, err = api.ServerConfig(ctx); err != nil {
			return result, err
		}
		if auto = findAccount(sc.Accounts, result.AutoUser); auto == nil {
			return result, i18n.Error("LOCAL_AUTO_USER_MISSING_AFTER_CREATE", "user", result.AutoUser)
		}
	} else if auto.IsAdmin || !auto.IsEnable {
		return result, i18n.Error("LOCAL_AUTO_USER_UNUSABLE", "user", result.AutoUser)
	}

	// 2. 書き込み先の付け替え
	expand := newPathExpander(req.GkillHome)
	autoReps := repsOf(sc.Repositories, result.AutoUser)
	targets, leftovers, notes, err := renameWriteReps(autoReps, device, expand)
	if err != nil {
		return result, err
	}
	result.Notes = append(result.Notes, notes...)
	if len(leftovers) > 0 {
		if err := api.UpdateUserReps(ctx, result.AutoUser, autoReps); err != nil {
			return result, i18n.Error("LOCAL_AUTO_USER_REPS_FAILED", "user", result.AutoUser, "err", err)
		}
		removeLeftovers(leftovers, sc.Repositories, expand)
	}

	// 3. パスワード
	if result.Created || req.ResetPassword {
		token := ""
		if auto.PasswordResetToken != nil {
			token = *auto.PasswordResetToken
		}
		if token == "" {
			if token, err = api.ResetToken(ctx, result.AutoUser); err != nil {
				return result, i18n.Error("LOCAL_AUTO_USER_RESET_FAILED", "user", result.AutoUser, "err", err)
			}
		}
		newPassword := req.NewPassword
		if newPassword == nil {
			newPassword = randomPassword
		}
		password, err := newPassword()
		if err != nil {
			return result, err
		}
		sum := sha256.Sum256([]byte(password))
		result.PasswordSHA256 = hex.EncodeToString(sum[:])
		if err := api.SetNewPassword(ctx, result.AutoUser, token, result.PasswordSHA256); err != nil {
			return result, i18n.Error("LOCAL_AUTO_USER_PASSWORD_FAILED", "user", result.AutoUser, "err", err)
		}
		result.Notes = append(result.Notes, i18n.M("LOCAL_NOTE_AUTO_USER_PASSWORD_SET", "user", result.AutoUser))
	}

	// 4. デフォルトの利用者に見せる
	if len(targets) == 0 {
		return result, nil
	}
	// rep には gkill の書き方（$GKILL_HOME の形）のまま書き、autolog が使う場所（設定に書く）は展開したものにする。
	screenshotRepDir := sibling(targets[0].File, ScreenshotRepPrefix+"_"+device)
	result.ScreenshotDir = expand(screenshotRepDir)
	if err := os.MkdirAll(result.ScreenshotDir, 0o755); err != nil {
		return result, i18n.Error("LOCAL_SCREENSHOT_DIR_CREATE_FAILED", "path", result.ScreenshotDir, "err", err)
	}
	newID := req.NewID
	if newID == nil {
		newID = randomUUID
	}
	mainReps := repsOf(sc.Repositories, result.MainUser)
	added := false
	for _, target := range append(targets, &Repository{Type: "directory", File: screenshotRepDir}) {
		name := repName(target.File)
		if covered := coveringRep(mainReps, target, expand); covered != nil {
			result.Notes = append(result.Notes, i18n.M("LOCAL_NOTE_REP_EXISTS", "user", result.MainUser, "rep", firstNonEmpty(covered.RepName, repName(covered.File))))
			continue
		}
		mainReps = append(mainReps, &Repository{
			ID:     newID(),
			UserID: result.MainUser,
			Device: sc.Device,
			Type:   target.Type,
			File:   target.File,
			// 読み取り専用。書き込み先を二重にすると gkill が起動時にエラーにする。
			UseToWrite: false,
			// 端末別の利用者が書き足したものを読み直す。
			IsWatchTargetForUpdateRep: true,
			IsExecuteIDFWhenReload:    target.Type == "directory",
			IsEnable:                  true,
		})
		added = true
		result.Notes = append(result.Notes, i18n.M("LOCAL_NOTE_REP_ADDED", "user", result.MainUser, "rep", name))
	}
	if added {
		if err := api.UpdateUserReps(ctx, result.MainUser, mainReps); err != nil {
			return result, i18n.Error("LOCAL_REP_ADD_FAILED", "user", result.MainUser, "err", err)
		}
	}
	return result, nil
}

// renameWriteReps は端末別の利用者の書き込み先のうち、gkill が作ったまま空のものを「Auto<種別>_<端末名>.db」へ付け替える
// （reps の中身を書き換える）。デフォルトの利用者に見せる rep の元（名前が Auto で始まるもの）と、
// 付け替えで使われなくなった元のファイル（leftovers。空なら付け替えていない）を返す。
//
// rep の場所は gkill の書き方（「$GKILL_HOME/datas/…」）のまま読み書きし、ファイルの有無と中身を見るときだけ expand で展開する。
// 展開した場所のフォルダが無いもの（gkill が利用者を作ったときの形ではない）は、記録がどこか別にあるかもしれないので触らない。
func renameWriteReps(reps []*Repository, device string, expand pathExpander) (targets []*Repository, leftovers []string, notes []string, err error) {
	for _, auto := range AutoReps {
		want := auto.Prefix + "_" + device + ".db"
		var write *Repository
		for _, rep := range reps {
			if rep.Type == auto.Type && rep.UseToWrite && rep.IsEnable {
				write = rep
				break
			}
		}
		if write == nil {
			notes = append(notes, i18n.M("LOCAL_NOTE_NO_WRITE_REP", "type", auto.Type))
			continue
		}
		base := filepath.Base(write.File)
		real := expand(write.File)
		switch {
		case strings.EqualFold(base, want):
		case strings.EqualFold(base, auto.GkillFile) && isDir(filepath.Dir(real)) && isEmptyOrMissing(real):
			newFile := sibling(write.File, want)
			if err := createEmpty(expand(newFile)); err != nil {
				return nil, nil, nil, err
			}
			leftovers = append(leftovers, write.File)
			write.File = newFile
			write.RepName = ""
		default:
			// 中身がある・手動で設定した。付け替えると書いた記録が見えなくなるので触らない。
			notes = append(notes, i18n.M("LOCAL_NOTE_MANUAL_WRITE_REP", "type", auto.Type, "file", base))
			continue
		}
		targets = append(targets, write)
	}
	return targets, leftovers, notes, nil
}

// removeLeftovers は付け替えの後に残った gkill のデフォルトのファイルを消す。
// 空のまま（gkill が作っただけ）で、どの利用者の rep もまだ指していないものだけを消す。
// all は付け替えた後の全利用者の rep（端末別の利用者の rep は renameWriteReps がその場で書き換えている）。
// 消せなくても（gkill が開いたままなど）害は無いので、エラーにしない。
func removeLeftovers(leftovers []string, all []*Repository, expand pathExpander) {
	for _, path := range leftovers {
		real := expand(path)
		if !isEmptyFile(real) || slices.ContainsFunc(all, func(r *Repository) bool { return r != nil && samePath(r.File, path, expand) }) {
			continue
		}
		_ = os.Remove(real)
	}
}

func isEmptyFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() == 0
}

// DefaultMainUser は記録を見せるデフォルトの利用者を返す。決められなければ空。
//
// gkill の自動ログインと同じ条件（パスワードなしの設定になっている・有効・管理者でない・パスワードの再設定待ちでない
// 利用者がちょうど1人）で選ぶ。クイックインストールの利用者がこれに当たる。当たらなければ、
// 有効な一般の利用者がちょうど1人ならその人。どちらも端末別の利用者（プレフィックス autoPrefix で始まる。
// プレフィックスが空ならデフォルトの形「…_auto_…」を含む）は数えない。
func DefaultMainUser(accounts []*Account, autoPrefix string) string {
	isAuto := func(a *Account) bool {
		if autoPrefix == "" {
			return strings.Contains(a.UserID, defaultPrefixSuffix)
		}
		return strings.HasPrefix(a.UserID, autoPrefix)
	}
	pick := func(ok func(a *Account) bool) string {
		found := ""
		for _, a := range accounts {
			if a == nil || !a.IsEnable || a.IsAdmin || isAuto(a) || !ok(a) {
				continue
			}
			if found != "" {
				return ""
			}
			found = a.UserID
		}
		return found
	}
	if user := pick(func(a *Account) bool { return a.AllowPasswordlessLocalLogin && a.PasswordResetToken == nil }); user != "" {
		return user
	}
	return pick(func(*Account) bool { return true })
}

// coveringRep は rep の並び reps のうち、target と同じファイルを指すもの（パターンに一致するものを含む）を返す。
func coveringRep(reps []*Repository, target *Repository, expand pathExpander) *Repository {
	for _, rep := range reps {
		if rep.Type != target.Type {
			continue
		}
		if samePath(rep.File, target.File, expand) {
			return rep
		}
		pattern := filepath.ToSlash(strings.ToLower(expand(rep.File)))
		if ok, err := filepath.Match(pattern, filepath.ToSlash(strings.ToLower(expand(target.File)))); err == nil && ok {
			return rep
		}
	}
	return nil
}

func repsOf(all []*Repository, user string) []*Repository {
	var reps []*Repository
	for _, rep := range all {
		if rep != nil && rep.UserID == user {
			reps = append(reps, rep)
		}
	}
	return reps
}

func findAccount(accounts []*Account, user string) *Account {
	i := slices.IndexFunc(accounts, func(a *Account) bool { return a != nil && a.UserID == user })
	if i < 0 {
		return nil
	}
	return accounts[i]
}

// repName は gkill が rep に付ける名前（ファイル名から拡張子を除いたもの）。
func repName(file string) string {
	base := filepath.Base(file)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func isEmptyOrMissing(path string) bool {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	return err == nil && !info.IsDir() && info.Size() == 0
}

// createEmpty は空のファイルを作る（gkill が利用者を作るときと同じ。中身は gkill が初めて開いたときに作る）。
// 既にあれば触らない。
func createEmpty(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return i18n.Error("LOCAL_REP_FILE_CREATE_FAILED", "path", path, "err", err)
	}
	return f.Close()
}

func samePath(a string, b string, expand pathExpander) bool {
	return strings.EqualFold(expand(a), expand(b))
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// sibling は path と同じフォルダの name を返す。区切りと「$GKILL_HOME」などの書き方は path のまま残す
// （gkill へ書き戻す rep の場所を、gkill の書き方から変えないため）。
func sibling(path string, name string) string {
	return strings.TrimSuffix(path, filepath.Base(path)) + name
}

// pathExpander は gkill の rep の場所（「$GKILL_HOME/…」「$HOME/…」の形を含む）を、ファイルを見られる場所にする。
type pathExpander func(string) string

// newPathExpander は gkill と同じ展開をする。gkill は起動時に GKILL_HOME を自分のホームにして os.ExpandEnv するが、
// autolog のプロセスにはその変数が無いので、ホームを渡して置き換える。gkillHome が空なら gkill のデフォルト（$HOME/gkill）。
// HOME が無い環境（Windows のデフォルト）では利用者のホームを使う。
func newPathExpander(gkillHome string) pathExpander {
	userHome := os.Getenv("HOME")
	if userHome == "" {
		userHome, _ = os.UserHomeDir()
	}
	if strings.TrimSpace(gkillHome) == "" && userHome != "" {
		gkillHome = filepath.Join(userHome, "gkill")
	}
	return func(path string) string {
		if path == "" {
			return ""
		}
		return filepath.Clean(os.Expand(path, func(name string) string {
			switch name {
			case "GKILL_HOME":
				return gkillHome
			case "HOME":
				return userHome
			}
			return os.Getenv(name)
		}))
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// randomPassword は端末別の利用者のパスワード。autolog だけが sha256 で持ち、平文はどこにも残さない。
func randomPassword() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", i18n.Error("LOCAL_PASSWORD_GENERATE_FAILED", "err", err)
	}
	return hex.EncodeToString(buf), nil
}

// randomUUID は rep の ID（gkill と同じ UUID の形）。
func randomUUID() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	buf[6] = buf[6]&0x0f | 0x40
	buf[8] = buf[8]&0x3f | 0x80
	h := hex.EncodeToString(buf)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// AdminLogin は管理者として入るための値。パスワードはこの1回だけ使い、保存しない。
type AdminLogin struct {
	User string
	// PasswordSHA256 は管理者のパスワードの sha256。Reset のときは使わない。
	PasswordSHA256 string
	// Reset は、管理者のパスワードを誰も知らない（gkill のクイックインストール）ときに、
	// gkill_server reset_password で無効にして、乱数で再設定してからログインする。再設定したパスワードは保存しない
	// （クイックインストールの直後と同じ「誰も知らない」状態に戻る）。
	Reset bool
}

// LinkAsAdmin は管理者として入り、Link を呼んで、管理者のセッションを閉じる。
// 再設定したら reset を true で返す（画面とログで知らせるため）。
func LinkAsAdmin(ctx context.Context, server *Server, endpoint Endpoint, login AdminLogin, req LinkRequest) (result LinkResult, reset bool, err error) {
	passwordSHA256 := login.PasswordSHA256
	if login.Reset {
		token, err := server.ResetPassword(ctx, login.User)
		if err != nil {
			return result, false, i18n.Error("LOCAL_ADMIN_RESET_FAILED", "user", login.User, "err", err)
		}
		password, err := randomPassword()
		if err != nil {
			return result, false, err
		}
		sum := sha256.Sum256([]byte(password))
		passwordSHA256 = hex.EncodeToString(sum[:])
		if err := SetNewPassword(ctx, endpoint, login.User, token, passwordSHA256); err != nil {
			// ここで止まると管理者のパスワードが無効のまま残る。gkill の reset_password の案内で直せる。
			return result, true, i18n.Error("LOCAL_ADMIN_RESET_INCOMPLETE", "user", login.User, "err", err)
		}
		reset = true
	}
	if passwordSHA256 == "" {
		return result, reset, i18n.Error("LOCAL_ADMIN_PASSWORD_EMPTY", "user", login.User)
	}
	admin, err := LoginAdmin(ctx, endpoint, login.User, passwordSHA256)
	if err != nil {
		return result, reset, err
	}
	defer admin.Logout(context.WithoutCancel(ctx))
	if req.GkillHome == "" {
		req.GkillHome = server.Home
	}
	result, err = Link(ctx, admin, req)
	return result, reset, err
}
