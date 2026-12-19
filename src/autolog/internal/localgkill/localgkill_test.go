package localgkill

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func fakeServer(out string, err error, got *[]string) *Server {
	s := New("gkill_server.exe", `C:\gkill_home`)
	s.run = func(_ context.Context, _ string, args []string) ([]byte, error) {
		*got = args
		return []byte(out), err
	}
	return s
}

// reset_password の出力（gkill の password_admin.go の形）からトークンを読む。
func TestResetPasswordReadsToken(t *testing.T) {
	var args []string
	out := "パスワードを無効化しました。下記のURLから設定しなおしてください。\n" +
		"有効期限: 2024-01-01T00:00:00+09:00\n" +
		"  admin : /set_new_password?user_id=admin&reset_token=token-123\n"
	token, err := fakeServer(out, nil, &args).ResetPassword(context.Background(), "admin")
	if err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}
	if token != "token-123" {
		t.Errorf("token = %q", token)
	}
	if !slices.Equal(args, []string{"reset_password", "admin", "--gkill_home_dir", `C:\gkill_home`}) {
		t.Errorf("args = %v", args)
	}
}

func TestResetPasswordRejectsOtherUser(t *testing.T) {
	var args []string
	out := "  testuser : /set_new_password?user_id=testuser&reset_token=token-123\n"
	if _, err := fakeServer(out, nil, &args).ResetPassword(context.Background(), "admin"); err == nil {
		t.Fatal("別の利用者のトークンを読んだ")
	}
	if _, err := fakeServer("", errors.New("exit 1"), &args).ResetPassword(context.Background(), "admin"); err == nil {
		t.Fatal("失敗を成功として返した")
	}
}

// fakeAPI は gkill の管理者の API のモック。呼ばれた順を calls に残す。
type fakeAPI struct {
	sc       *ServerConfig
	calls    []string
	tokens   map[string]string
	password map[string]string
	userDir  string
	failReps bool
}

func newFakeAPI(t *testing.T, accounts ...*Account) *fakeAPI {
	t.Helper()
	return &fakeAPI{
		sc:       &ServerConfig{EnableThisDevice: true, Device: "TestServer", Accounts: accounts},
		tokens:   map[string]string{},
		password: map[string]string{},
		userDir:  t.TempDir(),
	}
}

func (f *fakeAPI) ServerConfig(context.Context) (*ServerConfig, error) {
	f.calls = append(f.calls, "get_server_configs")
	// 呼ぶ側が書き換えてもモックの状態が変わらないよう、コピーを返す。
	copied := &ServerConfig{EnableThisDevice: true, Device: f.sc.Device}
	for _, a := range f.sc.Accounts {
		c := *a
		copied.Accounts = append(copied.Accounts, &c)
	}
	for _, r := range f.sc.Repositories {
		c := *r
		copied.Repositories = append(copied.Repositories, &c)
	}
	return copied, nil
}

// AddUser は gkill の initializeNewUserReps と同じく、利用者のフォルダに空のファイルと書き込み先の rep を作る。
func (f *fakeAPI) AddUser(_ context.Context, user string) error {
	f.calls = append(f.calls, "add_user:"+user)
	token := "token-" + user
	f.sc.Accounts = append(f.sc.Accounts, &Account{UserID: user, IsEnable: true, PasswordResetToken: &token})
	dir := filepath.Join(f.userDir, user)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, file := range []struct{ typ, name string }{
		{"timeis", "TimeIs.db"}, {"urlog", "URLog.db"}, {"kmemo", "Kmemo.db"}, {"tag", "Tag.db"}, {"mi", "Mi.db"},
	} {
		path := filepath.Join(dir, file.name)
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			return err
		}
		f.sc.Repositories = append(f.sc.Repositories, &Repository{
			ID: "id-" + user + "-" + file.typ, UserID: user, Device: "TestServer", Type: file.typ, File: path,
			UseToWrite: true, IsExecuteIDFWhenReload: true, IsEnable: true,
		})
	}
	return nil
}

func (f *fakeAPI) ResetToken(_ context.Context, user string) (string, error) {
	f.calls = append(f.calls, "reset_password:"+user)
	return "token-reset-" + user, nil
}

func (f *fakeAPI) SetNewPassword(_ context.Context, user string, token string, sha string) error {
	f.calls = append(f.calls, "set_new_password:"+user+":"+token)
	f.password[user] = sha
	for _, a := range f.sc.Accounts {
		if a.UserID == user {
			a.PasswordResetToken = nil
		}
	}
	return nil
}

func (f *fakeAPI) UpdateUserReps(_ context.Context, user string, reps []*Repository) error {
	f.calls = append(f.calls, "update_user_reps:"+user)
	if f.failReps {
		return errors.New("update_user_reps failed")
	}
	var kept []*Repository
	for _, r := range f.sc.Repositories {
		if r.UserID != user {
			kept = append(kept, r)
		}
	}
	for _, r := range reps {
		c := *r
		kept = append(kept, &c)
	}
	f.sc.Repositories = kept
	return nil
}

func (f *fakeAPI) repsOf(user string) []*Repository { return repsOf(f.sc.Repositories, user) }

func quickUser() *Account {
	return &Account{UserID: "testuser", IsEnable: true, AllowPasswordlessLocalLogin: true}
}

func linkRequest() LinkRequest {
	n := 0
	return LinkRequest{
		Device:      "Laptop",
		UserPrefix:  "testuser_auto_",
		NewPassword: func() (string, error) { return "password", nil },
		NewID: func() string {
			n++
			return "new-" + string(rune('0'+n))
		},
	}
}

// 初回: 利用者を作り、書き込み先を Auto の名前へ付け替え、パスワードを決め、デフォルトの利用者に読み取り専用の rep を足す。
func TestLinkCreatesAutoUserAndReadOnlyReps(t *testing.T) {
	api := newFakeAPI(t, &Account{UserID: "admin", IsAdmin: true, IsEnable: true}, quickUser())
	existing := &Repository{ID: "keep", UserID: "testuser", Type: "kmemo", File: `C:\data\testuser\Kmemo.db`, UseToWrite: true, IsEnable: true}
	api.sc.Repositories = append(api.sc.Repositories, existing)

	result, err := Link(context.Background(), api, linkRequest())
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	if result.AutoUser != "testuser_auto_Laptop" || result.MainUser != "testuser" || !result.Created {
		t.Errorf("result = %+v", result)
	}
	if result.PasswordSHA256 == "" || api.password["testuser_auto_Laptop"] != result.PasswordSHA256 {
		t.Errorf("パスワード = %q, gkill = %q", result.PasswordSHA256, api.password["testuser_auto_Laptop"])
	}
	want := []string{
		"get_server_configs", "add_user:testuser_auto_Laptop", "get_server_configs",
		"update_user_reps:testuser_auto_Laptop",
		"set_new_password:testuser_auto_Laptop:token-testuser_auto_Laptop",
		"update_user_reps:testuser",
	}
	if !slices.Equal(api.calls, want) {
		t.Errorf("calls = %v\nwant    %v", api.calls, want)
	}

	// 端末別の利用者の書き込み先は Auto<種別>_<端末名>.db。autolog が書かない種別（mi）はそのまま。
	for _, rep := range api.repsOf("testuser_auto_Laptop") {
		base := filepath.Base(rep.File)
		if rep.Type == "mi" {
			if base != "Mi.db" {
				t.Errorf("mi を付け替えた: %s", base)
			}
			continue
		}
		if !strings.HasPrefix(base, "Auto") || !strings.HasSuffix(base, "_Laptop.db") {
			t.Errorf("%s の書き込み先 = %s", rep.Type, base)
		}
		if _, err := os.Stat(rep.File); err != nil {
			t.Errorf("付け替え先のファイルが無い: %v", err)
		}
	}
	// 付け替えて使われなくなった gkill のデフォルトのファイル（空）は消す。付け替えない種別のファイルは残す。
	autoDir := filepath.Join(api.userDir, "testuser_auto_Laptop")
	for _, name := range []string{"TimeIs.db", "URLog.db", "Kmemo.db", "Tag.db"} {
		if _, err := os.Stat(filepath.Join(autoDir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("使われなくなった %s が残っている: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(autoDir, "Mi.db")); err != nil {
		t.Errorf("付け替えない Mi.db を消した: %v", err)
	}

	// デフォルトの利用者: 既存の rep は残り、Auto で始まる読み取り専用の rep が5つ（4種別＋スクリーンショット）増える。
	main := api.repsOf("testuser")
	if !slices.ContainsFunc(main, func(r *Repository) bool { return r.ID == "keep" }) {
		t.Error("既存の rep を消した")
	}
	var names []string
	for _, rep := range main {
		if rep.ID == "keep" {
			continue
		}
		names = append(names, repName(rep.File))
		if rep.UseToWrite || !rep.IsWatchTargetForUpdateRep || !rep.IsEnable || rep.UserID != "testuser" || rep.Device != "TestServer" {
			t.Errorf("rep %s = %+v", repName(rep.File), rep)
		}
		if rep.IsExecuteIDFWhenReload != (rep.Type == "directory") {
			t.Errorf("rep %s の IsExecuteIDFWhenReload = %v", repName(rep.File), rep.IsExecuteIDFWhenReload)
		}
	}
	slices.Sort(names)
	wantNames := []string{"AutoKmemo_Laptop", "AutoScreenshot_Laptop", "AutoTag_Laptop", "AutoTimeIs_Laptop", "AutoURLog_Laptop"}
	if !slices.Equal(names, wantNames) {
		t.Errorf("rep の名前 = %v, want %v", names, wantNames)
	}
	if info, err := os.Stat(result.ScreenshotDir); err != nil || !info.IsDir() {
		t.Errorf("スクリーンショットのフォルダ %s が無い: %v", result.ScreenshotDir, err)
	}
}

// 2回目: 何も作らず、パスワードも再設定せず、rep も足さない。
func TestLinkIsIdempotent(t *testing.T) {
	api := newFakeAPI(t, quickUser())
	if _, err := Link(context.Background(), api, linkRequest()); err != nil {
		t.Fatalf("Link: %v", err)
	}
	before := len(api.sc.Repositories)
	api.calls = nil

	result, err := Link(context.Background(), api, linkRequest())
	if err != nil {
		t.Fatalf("Link (2回目): %v", err)
	}
	if !slices.Equal(api.calls, []string{"get_server_configs"}) {
		t.Errorf("calls = %v（2回目に書き換えた）", api.calls)
	}
	if result.Created || result.PasswordSHA256 != "" || len(api.sc.Repositories) != before {
		t.Errorf("result = %+v, rep %d → %d", result, before, len(api.sc.Repositories))
	}
	if result.ScreenshotDir == "" {
		t.Error("2回目にスクリーンショットのフォルダを返さなかった")
	}
}

// 頼まれたら、既にいる利用者のパスワードを API で再設定する。
func TestLinkResetsPasswordWhenAsked(t *testing.T) {
	api := newFakeAPI(t, quickUser())
	if _, err := Link(context.Background(), api, linkRequest()); err != nil {
		t.Fatalf("Link: %v", err)
	}
	api.calls = nil
	req := linkRequest()
	req.ResetPassword = true
	result, err := Link(context.Background(), api, req)
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	want := []string{"get_server_configs", "reset_password:testuser_auto_Laptop", "set_new_password:testuser_auto_Laptop:token-reset-testuser_auto_Laptop"}
	if !slices.Equal(api.calls, want) || result.PasswordSHA256 == "" {
		t.Errorf("calls = %v, password = %q", api.calls, result.PasswordSHA256)
	}
}

// 途中（デフォルトの利用者へ rep を足すところ）で失敗しても、やり直せば最後まで進む。
func TestLinkRecoversAfterFailure(t *testing.T) {
	api := newFakeAPI(t, quickUser())
	api.failReps = true
	if _, err := Link(context.Background(), api, linkRequest()); err == nil {
		t.Fatal("失敗したのに成功を返した")
	}
	api.failReps = false
	req := linkRequest()
	req.ResetPassword = true // 設定を書く前に止まったので、autolog の手元にパスワードが無い
	result, err := Link(context.Background(), api, req)
	if err != nil {
		t.Fatalf("Link (やり直し): %v", err)
	}
	if len(api.repsOf("testuser")) == 0 || result.PasswordSHA256 == "" {
		t.Errorf("やり直しで rep かパスワードが揃わない: %+v", result)
	}
	for _, rep := range api.repsOf("testuser_auto_Laptop") {
		if rep.Type == "timeis" && filepath.Base(rep.File) != "AutoTimeIs_Laptop.db" {
			t.Errorf("付け替えが残っていない: %s", rep.File)
		}
	}
}

// 中身のある書き込み先（手動で入れた環境の端末別の利用者）は付け替えず、デフォルトの利用者にも足さない。
func TestLinkLeavesManualAutoUserAlone(t *testing.T) {
	api := newFakeAPI(t, quickUser(), &Account{UserID: "testuser_auto_Laptop", IsEnable: true})
	dir := filepath.Join(api.userDir, "testuser_auto_Laptop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "TimeIs.db")
	if err := os.WriteFile(file, []byte("SQLite format 3"), 0o644); err != nil {
		t.Fatal(err)
	}
	api.sc.Repositories = append(api.sc.Repositories, &Repository{UserID: "testuser_auto_Laptop", Type: "timeis", File: file, UseToWrite: true, IsEnable: true})

	result, err := Link(context.Background(), api, linkRequest())
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	if !slices.Equal(api.calls, []string{"get_server_configs"}) {
		t.Errorf("calls = %v", api.calls)
	}
	if result.ScreenshotDir != "" || len(api.repsOf("testuser")) != 0 {
		t.Errorf("手動で入れた利用者に rep を足した: %+v", result)
	}
}

// デフォルトの利用者が同じファイルを（パターンで）含む rep を持っていれば足さない。
func TestLinkSkipsCoveredReps(t *testing.T) {
	api := newFakeAPI(t, quickUser())
	api.sc.Repositories = append(api.sc.Repositories, &Repository{
		ID: "glob", UserID: "testuser", Type: "timeis", File: filepath.Join(api.userDir, "*", "AutoTimeIs_*.db"), IsEnable: true,
	})
	if _, err := Link(context.Background(), api, linkRequest()); err != nil {
		t.Fatalf("Link: %v", err)
	}
	count := 0
	for _, rep := range api.repsOf("testuser") {
		if rep.Type == "timeis" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("timeis の rep = %d 件, want 1（パターンに一致するのに足した）", count)
	}
}

func TestDefaultMainUser(t *testing.T) {
	token := "pending"
	cases := []struct {
		name     string
		accounts []*Account
		want     string
	}{
		{"パスワードなしの利用者が1人", []*Account{{UserID: "admin", IsAdmin: true, IsEnable: true}, quickUser(), {UserID: "testuser2", IsEnable: true}}, "testuser"},
		{"パスワードなしの利用者がいなければ一般の利用者が1人", []*Account{{UserID: "testuser", IsEnable: true}}, "testuser"},
		{"端末別の利用者は数えない", []*Account{{UserID: "testuser", IsEnable: true}, {UserID: "testuser_auto_PC", IsEnable: true}}, "testuser"},
		{"再設定待ちは自動ログインの対象にしない", []*Account{{UserID: "testuser", IsEnable: true, AllowPasswordlessLocalLogin: true, PasswordResetToken: &token}, {UserID: "testuser2", IsEnable: true}}, ""},
		{"一般の利用者が2人", []*Account{{UserID: "testuser", IsEnable: true}, {UserID: "testuser2", IsEnable: true}}, ""},
		{"無効な利用者は数えない", []*Account{{UserID: "testuser", IsEnable: true}, {UserID: "testuser2"}}, "testuser"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DefaultMainUser(c.accounts, "testuser_auto_"); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestLinkRejectsInvalidUserID(t *testing.T) {
	api := newFakeAPI(t, quickUser())
	req := linkRequest()
	req.Device = "ノート"
	if _, err := Link(context.Background(), api, req); err == nil {
		t.Fatal("gkill が受け付けない利用者 ID を通した")
	}
	if len(api.calls) != 0 {
		t.Errorf("calls = %v", api.calls)
	}
}

// 転送するときに mtime（撮影時刻）を保ち、書き終わっていないものは転送しない。
func TestMoveScreenshotsKeepsModTime(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	now := time.Date(2024, 1, 2, 12, 0, 0, 0, time.Local)
	old := now.Add(-time.Hour)
	write := func(name string, at time.Time) {
		t.Helper()
		path := filepath.Join(src, name)
		if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write("old.webp", old)
	write("fresh.webp", now.Add(-10*time.Second))
	write("note.txt", old)

	moved, err := MoveScreenshots(src, dst, now)
	if err != nil || moved != 1 {
		t.Fatalf("moved = %d, err = %v", moved, err)
	}
	info, err := os.Stat(filepath.Join(dst, "2024-01", "old.webp"))
	if err != nil {
		t.Fatalf("転送していない: %v", err)
	}
	if !info.ModTime().Equal(old) {
		t.Errorf("mtime = %v, want %v", info.ModTime(), old)
	}
	for _, name := range []string{"fresh.webp", "note.txt"} {
		if _, err := os.Stat(filepath.Join(src, name)); err != nil {
			t.Errorf("%s を転送した: %v", name, err)
		}
	}

	// 途中で止まった後: 転送先に同じものがあれば、元を消して済ませる。
	write("old.webp", old)
	if moved, err := MoveScreenshots(src, dst, now); err != nil || moved != 1 {
		t.Fatalf("再実行: moved = %d, err = %v", moved, err)
	}
	if _, err := os.Stat(filepath.Join(src, "old.webp")); !os.IsNotExist(err) {
		t.Errorf("元が残った: %v", err)
	}
}

func TestImportScreenshotsCallsIDF(t *testing.T) {
	var args []string
	s := fakeServer("", nil, &args)
	dst := filepath.Join(t.TempDir(), "AutoScreenshot_Laptop")
	if _, err := s.ImportScreenshots(context.Background(), t.TempDir(), dst, time.Now()); err != nil {
		t.Fatalf("ImportScreenshots: %v", err)
	}
	if !slices.Equal(args, []string{"idf", dst, "--gkill_home_dir", `C:\gkill_home`}) {
		t.Errorf("args = %v", args)
	}
	if _, err := s.ImportScreenshots(context.Background(), t.TempDir(), "", time.Now()); err == nil {
		t.Error("転送先が空なのに成功した")
	}
}

// プレフィックスを決めていなければ「<デフォルトの利用者>_auto_」にする。
func TestLinkDefaultsPrefixFromMainUser(t *testing.T) {
	api := newFakeAPI(t, quickUser(), &Account{UserID: "testuser_auto_OldPC", IsEnable: true})
	req := linkRequest()
	req.UserPrefix = ""
	result, err := Link(context.Background(), api, req)
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	if result.UserPrefix != "testuser_auto_" || result.AutoUser != "testuser_auto_Laptop" || result.MainUser != "testuser" {
		t.Errorf("result = %+v", result)
	}
}

// gkillHomeAutoUser は、gkill の書き方（「$GKILL_HOME/datas/<利用者>/<ファイル>」）の書き込み先を持つ端末別の利用者を用意する。
// contents は種別ごとのファイルの中身（nil は空のファイル、キーが無い種別はファイルを作らない）。
// makeDir が false ならフォルダも作らない。gkill のホームとして使う一時フォルダを返す。
func gkillHomeAutoUser(t *testing.T, api *fakeAPI, contents map[string][]byte, makeDir bool) string {
	t.Helper()
	home := t.TempDir()
	user := "testuser_auto_Laptop"
	api.sc.Accounts = append(api.sc.Accounts, &Account{UserID: user, IsEnable: true})
	dir := filepath.Join(home, "datas", user)
	if makeDir {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, auto := range AutoReps {
		if content, ok := contents[auto.Type]; ok {
			if err := os.WriteFile(filepath.Join(dir, auto.GkillFile), content, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		api.sc.Repositories = append(api.sc.Repositories, &Repository{
			ID: "id-" + auto.Type, UserID: user, Device: "TestServer", Type: auto.Type,
			File: "$GKILL_HOME/datas/" + user + "/" + auto.GkillFile, UseToWrite: true, IsEnable: true,
		})
	}
	return home
}

// gkill の rep の場所が「$GKILL_HOME/…」の形でも、gkill のホームで展開してファイルを見て付け替える。
// gkill へ書き戻す場所は「$GKILL_HOME/…」の形のまま。
func TestLinkExpandsGkillHome(t *testing.T) {
	api := newFakeAPI(t, quickUser())
	home := gkillHomeAutoUser(t, api, map[string][]byte{"timeis": nil, "urlog": nil, "kmemo": nil, "tag": nil}, true)
	req := linkRequest()
	req.GkillHome = home

	result, err := Link(context.Background(), api, req)
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	dir := filepath.Join(home, "datas", "testuser_auto_Laptop")
	for _, rep := range api.repsOf("testuser_auto_Laptop") {
		want := "$GKILL_HOME/datas/testuser_auto_Laptop/" + autoRepOf(t, rep.Type).Prefix + "_Laptop.db"
		if rep.File != want {
			t.Errorf("%s の書き込み先 = %s, want %s", rep.Type, rep.File, want)
		}
		if _, err := os.Stat(filepath.Join(dir, filepath.Base(want))); err != nil {
			t.Errorf("付け替え先のファイルが gkill のホームに無い: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "TimeIs.db")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("使われなくなった TimeIs.db が残っている: %v", err)
	}
	// デフォルトの利用者の rep も gkill の書き方のまま。autolog が使うスクリーンショットのフォルダは展開した場所。
	for _, rep := range api.repsOf("testuser") {
		if !strings.HasPrefix(rep.File, "$GKILL_HOME/datas/testuser_auto_Laptop/") {
			t.Errorf("デフォルトの利用者の rep = %s", rep.File)
		}
	}
	if want := filepath.Join(dir, "AutoScreenshot_Laptop"); result.ScreenshotDir != want {
		t.Errorf("ScreenshotDir = %s, want %s", result.ScreenshotDir, want)
	}
	if info, err := os.Stat(result.ScreenshotDir); err != nil || !info.IsDir() {
		t.Errorf("スクリーンショットのフォルダが無い: %v", err)
	}
}

// 「$GKILL_HOME/…」の形でも、中身のある書き込み先は付け替えない（記録が見えなくなるため）。
func TestLinkKeepsFilledRepUnderGkillHome(t *testing.T) {
	api := newFakeAPI(t, quickUser())
	content := []byte("SQLite format 3")
	home := gkillHomeAutoUser(t, api, map[string][]byte{"timeis": content}, true)
	req := linkRequest()
	req.GkillHome = home

	if _, err := Link(context.Background(), api, req); err != nil {
		t.Fatalf("Link: %v", err)
	}
	dir := filepath.Join(home, "datas", "testuser_auto_Laptop")
	for _, rep := range api.repsOf("testuser_auto_Laptop") {
		if rep.Type == "timeis" && rep.File != "$GKILL_HOME/datas/testuser_auto_Laptop/TimeIs.db" {
			t.Errorf("中身のある TimeIs.db を付け替えた: %s", rep.File)
		}
	}
	if got, err := os.ReadFile(filepath.Join(dir, "TimeIs.db")); err != nil || string(got) != string(content) {
		t.Errorf("TimeIs.db の中身が変わった: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "AutoTimeIs_Laptop.db")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("中身のある書き込み先の隣に AutoTimeIs_Laptop.db を作った: %v", err)
	}
}

// 展開した場所のフォルダが無い書き込み先（gkill が利用者を作ったときの形ではない）は、付け替えもファイル作りもしない。
func TestLinkLeavesRepWithMissingFolder(t *testing.T) {
	api := newFakeAPI(t, quickUser())
	home := gkillHomeAutoUser(t, api, nil, false)
	req := linkRequest()
	req.GkillHome = home

	result, err := Link(context.Background(), api, req)
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	if !slices.Equal(api.calls, []string{"get_server_configs"}) {
		t.Errorf("calls = %v（フォルダの無い書き込み先を書き換えた）", api.calls)
	}
	if result.ScreenshotDir != "" {
		t.Errorf("ScreenshotDir = %s", result.ScreenshotDir)
	}
	if _, err := os.Stat(filepath.Join(home, "datas")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("gkill のホームにフォルダを作った: %v", err)
	}
}

func autoRepOf(t *testing.T, typ string) AutoRep {
	t.Helper()
	i := slices.IndexFunc(AutoReps, func(a AutoRep) bool { return a.Type == typ })
	if i < 0 {
		t.Fatalf("autolog が書かない種別: %s", typ)
	}
	return AutoReps[i]
}

// 使われなくなったファイルでも、中身があるものと、まだどれかの rep が指すものは消さない。
func TestRemoveLeftoversKeepsUsedFiles(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "TimeIs.db")
	filled := filepath.Join(dir, "URLog.db")
	shared := filepath.Join(dir, "Kmemo.db")
	for path, content := range map[string][]byte{empty: nil, filled: []byte("data"), shared: nil} {
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	all := []*Repository{{UserID: "testuser", Type: "kmemo", File: shared}}

	removeLeftovers([]string{empty, filled, shared, filepath.Join(dir, "Missing.db")}, all, newPathExpander(""))

	if _, err := os.Stat(empty); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("空で使われていない %s が残っている: %v", empty, err)
	}
	for _, path := range []string{filled, shared} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s を消した: %v", path, err)
		}
	}
}
