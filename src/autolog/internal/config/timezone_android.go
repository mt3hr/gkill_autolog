//go:build android

package config

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
)

// InitLocalTimezone は time.Local を端末のタイムゾーンに合わせる。
//
// Go は Android では time.Local を UTC に固定する
// (標準ライブラリ zoneinfo_android.go の initLocal が localLoc = *UTC のまま)。
// そのままだと記録した時刻がすべて +00:00 になり、
// PC 側が書いた +09:00 の行と混ざる。
//
// 生ログも gkill も時刻を文字列で持ち、その文字列で並べ替えるため、
// オフセットが混ざると並び順が時刻順と一致しなくなる。
// 絶対時刻としては正しくても、記録してしまうと後から直すのが難しい。
//
// time.LoadLocation 自体は Android でも動く（tzdata を読める）ので、
// どのタイムゾーンかを自分で決めて time.Local に入れてやればよい。
func InitLocalTimezone() error {
	name := strings.TrimSpace(os.Getenv("TZ"))
	if name == "" {
		name = androidSystemTimezone()
	}
	if name == "" {
		// 設定を読む前なので、OS の言語で出す。
		return i18n.Error("CONFIG_TIMEZONE_UNKNOWN")
	}

	location, err := time.LoadLocation(name)
	if err != nil {
		return i18n.Error("CONFIG_TIMEZONE_INVALID", "name", strconv.Quote(name), "err", err)
	}

	time.Local = location
	return nil
}

// androidSystemTimezone は Android の設定からタイムゾーン名を取る。
//
// Android は環境変数 TZ を設定しない。bionic の libc はシステムプロパティを直接見るが、
// Go はそれを見ないので getprop で取り出す。
func androidSystemTimezone() string {
	output, err := exec.Command("getprop", "persist.sys.timezone").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}
