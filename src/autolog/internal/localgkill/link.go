package localgkill

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// AutoRep は端末別の利用者が書く rep と、既定の利用者に見せるときの名前。
type AutoRep struct {
	// Type は gkill の rep の種別。
	Type string
	// GkillFile は gkill が利用者を作るときに置くファイルの名前（do_initialize）。
	GkillFile string
	// Prefix は rep の名前の頭。ファイル名を「<Prefix>_<端末名>.db」にして、rep の名前をそれにする
	// （gkill は rep の名前をファイル名から付けるため）。手で入れていた頃の形「Auto<種別>_<端末名>_*」に合わせる。
	Prefix string
}

// AutoReps は autolog が書く種別（gkillclient が呼ぶ add_timeis・add_urlog・add_kmemo・add_tag）。
var AutoReps = []AutoRep{
	{Type: "timeis", GkillFile: "TimeIs.db", Prefix: "AutoTimeIs"},
	{Type: "urlog", GkillFile: "URLog.db", Prefix: "AutoURLog"},
	{Type: "kmemo", GkillFile: "Kmemo.db", Prefix: "AutoKmemo"},
	{Type: "tag", GkillFile: "Tag.db", Prefix: "AutoTag"},
}

// ScreenshotRepPrefix はスクリーンショットのフォルダの rep の名前の頭。
const ScreenshotRepPrefix = "AutoScreenshot"

// defaultPrefixSuffix は接頭辞を決めていないときに既定の利用者の ID へ付ける部分（手で入れていた頃の形 <利用者>_auto_<端末名>）。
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
	// UserPrefix は端末別の利用者の接頭辞（利用者 ID は <接頭辞><端末名>）。空なら「<既定の利用者>_auto_」。
	UserPrefix string
	// MainUser は記録を読み取り専用で見せる利用者。空なら DefaultMainUser で決める。
	MainUser string
	// ResetPassword は、利用者が既にいてもパスワードを決め直すか（autolog の手元にパスワードが無いとき）。
	ResetPassword bool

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
	// ScreenshotDir はスクリーンショットを置くフォルダ（既定の利用者の rep が指す）。
	ScreenshotDir string
	// Notes は画面とログに出す、したこと・しなかったこと。
	Notes []string
}

// Link は端末別の利用者を用意し、既定の利用者から読み取り専用で見えるようにする。冪等。
//
// 順序:
//  1. 端末別の利用者が無ければ作る（gkill が既定の rep と空のファイルを作る）
//  2. autolog が書く4種別の書き込み先を「Auto<種別>_<端末名>.db」へ付け替える。
//     付け替えるのは gkill が作ったまま空のファイルだけ。中身があるもの・手で整えたものには触らない
//  3. 作ったか、頼まれたらパスワードを決める
//  4. 既定の利用者に、同じファイルを指す読み取り専用の rep と、スクリーンショットのフォルダの rep を足す。
//     update_user_reps は全件置換なので、今の rep を読んでから足す。既にある rep は消さない。
//     同じファイルを指す rep（パターンで覆うものを含む）が既にあれば足さない（二重に見えるため）
func Link(ctx context.Context, api LinkAPI, req LinkRequest) (LinkResult, error) {
	var result LinkResult
	device := strings.TrimSpace(req.Device)
	if device == "" || !userIDPattern.MatchString(req.UserPrefix+device) {
		return result, fmt.Errorf("端末名 %q は gkill の利用者 ID に使えない（英数字と _ . - の64文字まで）", device)
	}

	sc, err := api.ServerConfig(ctx)
	if err != nil {
		return result, err
	}

	// 既定の利用者
	result.MainUser = strings.TrimSpace(req.MainUser)
	if result.MainUser == "" {
		result.MainUser = DefaultMainUser(sc.Accounts, req.UserPrefix)
		if result.MainUser == "" {
			return result, errors.New("記録を見せる利用者を決められない（gkill の一般の利用者が1人ではない）。利用者 ID を指定してください")
		}
	}
	main := findAccount(sc.Accounts, result.MainUser)
	switch {
	case main == nil:
		return result, fmt.Errorf("記録を見せる利用者 %s が gkill にいない", result.MainUser)
	case main.IsAdmin || !main.IsEnable:
		return result, fmt.Errorf("記録を見せる利用者 %s は管理者か、無効になっている", result.MainUser)
	}
	result.UserPrefix = req.UserPrefix
	if result.UserPrefix == "" {
		result.UserPrefix = result.MainUser + defaultPrefixSuffix
	}
	result.AutoUser = result.UserPrefix + device
	if !userIDPattern.MatchString(result.AutoUser) || strings.Contains(result.AutoUser, "..") {
		return result, fmt.Errorf("端末別の利用者 ID %q は gkill の利用者 ID にできない（英数字と _ . - の64文字まで）", result.AutoUser)
	}
	if result.MainUser == result.AutoUser {
		return result, fmt.Errorf("記録を見せる利用者 %s が端末別の利用者と同じ", result.MainUser)
	}

	// 1. 端末別の利用者
	auto := findAccount(sc.Accounts, result.AutoUser)
	if auto == nil {
		if err := api.AddUser(ctx, result.AutoUser); err != nil {
			return result, fmt.Errorf("端末別の利用者 %s を作れない: %w", result.AutoUser, err)
		}
		result.Created = true
		result.Notes = append(result.Notes, "端末別の利用者 "+result.AutoUser+" を作った")
		if sc, err = api.ServerConfig(ctx); err != nil {
			return result, err
		}
		if auto = findAccount(sc.Accounts, result.AutoUser); auto == nil {
			return result, fmt.Errorf("作った利用者 %s が gkill の一覧に無い", result.AutoUser)
		}
	} else if auto.IsAdmin || !auto.IsEnable {
		return result, fmt.Errorf("端末別の利用者 %s は管理者か、無効になっている", result.AutoUser)
	}

	// 2. 書き込み先の付け替え
	autoReps := repsOf(sc.Repositories, result.AutoUser)
	targets, leftovers, notes, err := renameWriteReps(autoReps, device)
	if err != nil {
		return result, err
	}
	result.Notes = append(result.Notes, notes...)
	if len(leftovers) > 0 {
		if err := api.UpdateUserReps(ctx, result.AutoUser, autoReps); err != nil {
			return result, fmt.Errorf("端末別の利用者 %s の書き込み先を付け替えられない: %w", result.AutoUser, err)
		}
		removeLeftovers(leftovers, sc.Repositories)
	}

	// 3. パスワード
	if result.Created || req.ResetPassword {
		token := ""
		if auto.PasswordResetToken != nil {
			token = *auto.PasswordResetToken
		}
		if token == "" {
			if token, err = api.ResetToken(ctx, result.AutoUser); err != nil {
				return result, fmt.Errorf("端末別の利用者 %s のパスワードを決め直せない: %w", result.AutoUser, err)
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
			return result, fmt.Errorf("端末別の利用者 %s のパスワードを決められない: %w", result.AutoUser, err)
		}
		result.Notes = append(result.Notes, "端末別の利用者 "+result.AutoUser+" のパスワードを決めた（autolog だけが使う）")
	}

	// 4. 既定の利用者に見せる
	if len(targets) == 0 {
		return result, nil
	}
	result.ScreenshotDir = filepath.Join(filepath.Dir(targets[0].File), ScreenshotRepPrefix+"_"+device)
	if err := os.MkdirAll(result.ScreenshotDir, 0o755); err != nil {
		return result, fmt.Errorf("スクリーンショットのフォルダを作れない %s: %w", result.ScreenshotDir, err)
	}
	newID := req.NewID
	if newID == nil {
		newID = randomUUID
	}
	mainReps := repsOf(sc.Repositories, result.MainUser)
	added := false
	for _, target := range append(targets, &Repository{Type: "directory", File: result.ScreenshotDir}) {
		name := repName(target.File)
		if covered := coveringRep(mainReps, target); covered != nil {
			result.Notes = append(result.Notes, fmt.Sprintf("%s の rep %s は既にあるので足さない", result.MainUser, firstNonEmpty(covered.RepName, repName(covered.File))))
			continue
		}
		mainReps = append(mainReps, &Repository{
			ID:     newID(),
			UserID: result.MainUser,
			Device: sc.Device,
			Type:   target.Type,
			File:   target.File,
			// 読み取り専用。書き込み先を二重にすると gkill が起動時に誤りにする。
			UseToWrite: false,
			// 端末別の利用者が書き足したものを読み直す。
			IsWatchTargetForUpdateRep: true,
			IsExecuteIDFWhenReload:    target.Type == "directory",
			IsEnable:                  true,
		})
		added = true
		result.Notes = append(result.Notes, fmt.Sprintf("%s に読み取り専用の rep %s を足した", result.MainUser, name))
	}
	if added {
		if err := api.UpdateUserReps(ctx, result.MainUser, mainReps); err != nil {
			return result, fmt.Errorf("%s に rep を足せない: %w", result.MainUser, err)
		}
	}
	return result, nil
}

// renameWriteReps は端末別の利用者の書き込み先のうち、gkill が作ったまま空のものを「Auto<種別>_<端末名>.db」へ付け替える
// （reps の中身を書き換える）。既定の利用者に見せる rep の元（名前が Auto で始まるもの）と、
// 付け替えで使われなくなった元のファイル（leftovers。空なら付け替えていない）を返す。
func renameWriteReps(reps []*Repository, device string) (targets []*Repository, leftovers []string, notes []string, err error) {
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
			notes = append(notes, fmt.Sprintf("%s の書き込み先が無いので、既定の利用者には見せない", auto.Type))
			continue
		}
		base := filepath.Base(write.File)
		switch {
		case strings.EqualFold(base, want):
		case strings.EqualFold(base, auto.GkillFile) && isEmptyOrMissing(write.File):
			newFile := filepath.Join(filepath.Dir(write.File), want)
			if err := createEmpty(newFile); err != nil {
				return nil, nil, nil, err
			}
			leftovers = append(leftovers, write.File)
			write.File = newFile
			write.RepName = ""
		default:
			// 中身がある・手で整えた。付け替えると書いた記録が見えなくなるので触らない。
			notes = append(notes, fmt.Sprintf("%s の書き込み先 %s は手で整えた形なので、既定の利用者には足さない", auto.Type, base))
			continue
		}
		targets = append(targets, write)
	}
	return targets, leftovers, notes, nil
}

// removeLeftovers は付け替えの後に残った gkill の既定のファイルを消す。
// 空のまま（gkill が作っただけ）で、どの利用者の rep もまだ指していないものだけを消す。
// all は付け替えた後の全利用者の rep（端末別の利用者の rep は renameWriteReps がその場で書き換えている）。
// 消せなくても（gkill が開いたままなど）害は無いので、誤りにしない。
func removeLeftovers(leftovers []string, all []*Repository) {
	for _, path := range leftovers {
		if !isEmptyFile(path) || slices.ContainsFunc(all, func(r *Repository) bool { return r != nil && samePath(r.File, path) }) {
			continue
		}
		_ = os.Remove(path)
	}
}

func isEmptyFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() == 0
}

// DefaultMainUser は記録を見せる既定の利用者を返す。決められなければ空。
//
// gkill の自動ログインと同じ条件（パスワードなしの印がある・有効・管理者でない・パスワードの決め直し待ちでない
// 利用者がちょうど1人）で選ぶ。クイックインストールの利用者がこれに当たる。当たらなければ、
// 有効な一般の利用者がちょうど1人ならその人。どちらも端末別の利用者（接頭辞 autoPrefix で始まる。
// 接頭辞が空なら既定の形「…_auto_…」を含む）は数えない。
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

// coveringRep は rep の並び reps のうち、target と同じファイルを指すもの（パターンで覆うものを含む）を返す。
func coveringRep(reps []*Repository, target *Repository) *Repository {
	for _, rep := range reps {
		if rep.Type != target.Type {
			continue
		}
		if samePath(rep.File, target.File) {
			return rep
		}
		pattern := filepath.ToSlash(strings.ToLower(filepath.Clean(os.ExpandEnv(rep.File))))
		if ok, err := filepath.Match(pattern, filepath.ToSlash(strings.ToLower(filepath.Clean(target.File)))); err == nil && ok {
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
		return fmt.Errorf("rep のファイルを作れない %s: %w", path, err)
	}
	return f.Close()
}

func samePath(a string, b string) bool {
	return strings.EqualFold(filepath.Clean(os.ExpandEnv(a)), filepath.Clean(os.ExpandEnv(b)))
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
		return "", fmt.Errorf("パスワードを作れない: %w", err)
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
	// gkill_server reset_password で無効にして、乱数で決め直してから入る。決め直したパスワードは保存しない
	// （クイックインストールの直後と同じ「誰も知らない」状態に戻る）。
	Reset bool
}

// LinkAsAdmin は管理者として入り、Link を呼んで、管理者のセッションを閉じる。
// 決め直したら reset を true で返す（画面とログで知らせるため）。
func LinkAsAdmin(ctx context.Context, server *Server, endpoint Endpoint, login AdminLogin, req LinkRequest) (result LinkResult, reset bool, err error) {
	passwordSHA256 := login.PasswordSHA256
	if login.Reset {
		token, err := server.ResetPassword(ctx, login.User)
		if err != nil {
			return result, false, fmt.Errorf("gkill の管理者 %s のパスワードを決め直せない: %w", login.User, err)
		}
		password, err := randomPassword()
		if err != nil {
			return result, false, err
		}
		sum := sha256.Sum256([]byte(password))
		passwordSHA256 = hex.EncodeToString(sum[:])
		if err := SetNewPassword(ctx, endpoint, login.User, token, passwordSHA256); err != nil {
			// ここで止まると管理者のパスワードが無効のまま残る。gkill の reset_password の案内で直せる。
			return result, true, fmt.Errorf("gkill の管理者 %s のパスワードを決め直す途中で失敗した（gkill_server reset_password %s で決め直してください）: %w", login.User, login.User, err)
		}
		reset = true
	}
	if passwordSHA256 == "" {
		return result, reset, fmt.Errorf("gkill の管理者 %s のパスワードが空", login.User)
	}
	admin, err := LoginAdmin(ctx, endpoint, login.User, passwordSHA256)
	if err != nil {
		return result, reset, err
	}
	defer admin.Logout(context.WithoutCancel(ctx))
	result, err = Link(ctx, admin, req)
	return result, reset, err
}
