package normalize

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mt3hr/gkill_autolog/src/autolog/internal/i18n"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
)

// TestMain は OS の言語を ja に固定する。言語を指定しない Options の出力（記録の値）は OS の言語で決まり、
// CI（Linux の LANG=C.UTF-8 → 英語）と手元（日本語）で変わるため。
func TestMain(m *testing.M) {
	restore := i18n.SetOSLanguageForTesting("ja")
	code := m.Run()
	restore()
	os.Exit(code)
}

// i18nEvents は記録の値に訳した文字列が入る3種（端末利用・充電・通知）をそろえた生ログ。
func i18nEvents(t *testing.T) []*rawlog.Event {
	t.Helper()
	return []*rawlog.Event{
		event(t, "s1", rawlog.EventSession, 0, nil, rawlog.SessionPayload{Action: rawlog.SessionUnlock}),
		event(t, "s2", rawlog.EventSession, 90*min, nil, rawlog.SessionPayload{Action: rawlog.SessionLock}),
		event(t, "p1", rawlog.EventPower, 0, nil, rawlog.PowerPayload{Charging: true}),
		event(t, "p2", rawlog.EventPower, 50*min, nil, rawlog.PowerPayload{Charging: false}),
		notificationEvent(t, "n1", 0, "k1", "件名", "本文", false),
	}
}

// 記録の値は書く時点の言語で書く。ja は多言語化する前と1バイトも違わないこと（既存の記録と検索を変えない）。
func TestRecordValuesFollowLanguage(t *testing.T) {
	cases := []struct {
		lang         string
		usage        string
		charge       string
		notification string
	}{
		{"ja", "端末利用", "充電", "アプリ：Gmail\nタイトル：件名\n本文：本文"},
		{"en", "Device use", "Charging", "App: Gmail\nTitle: 件名\nBody: 本文"},
	}
	for _, c := range cases {
		t.Run(c.lang, func(t *testing.T) {
			result := runNormalizeWith(t, i18nEvents(t), Options{Cutoff: base().Add(120 * min), Language: c.lang})
			if got := proposalsBySource(result, SourceDevice); len(got) != 1 || got[0].Title != c.usage {
				t.Errorf("端末利用 = %+v, want title %q", got, c.usage)
			}
			if got := proposalsBySource(result, SourceCharge); len(got) != 1 || got[0].Title != c.charge {
				t.Errorf("充電 = %+v, want title %q", got, c.charge)
			}
			if got := proposalsBySource(result, SourceNotification); len(got) != 1 || got[0].Content != c.notification {
				t.Errorf("通知 = %+v, want content %q", got, c.notification)
			}
		})
	}
}

// どの言語でも、記録の値に空や訳し漏れ（キーそのもの）が出ないこと。
func TestRecordValuesAreTranslatedInEveryLanguage(t *testing.T) {
	for _, lang := range i18n.SupportedLanguages {
		result := runNormalizeWith(t, i18nEvents(t), Options{Cutoff: base().Add(120 * min), Language: lang})
		for _, p := range result.Proposals {
			text := p.Title + p.Content
			if strings.TrimSpace(text) == "" || strings.Contains(text, "RECORD_") {
				t.Errorf("%s: %s の値が訳されていない: %q", lang, p.Source, text)
			}
		}
	}
}

// 言語を変えても書き込み候補の ID と元イベントは変わらない（ID・書き込み履歴のキーに訳した文字列を混ぜない）。
// 変わると、同じ観測が別の Kyou として二重に書かれる。
func TestLanguageDoesNotChangeIDs(t *testing.T) {
	ja := runNormalizeWith(t, i18nEvents(t), Options{Cutoff: base().Add(120 * min), Language: "ja"})
	for _, lang := range i18n.SupportedLanguages {
		other := runNormalizeWith(t, i18nEvents(t), Options{Cutoff: base().Add(120 * min), Language: lang})
		if len(other.Proposals) != len(ja.Proposals) {
			t.Fatalf("%s: 件数 = %d, want %d", lang, len(other.Proposals), len(ja.Proposals))
		}
		for i := range ja.Proposals {
			a, b := ja.Proposals[i], other.Proposals[i]
			if a.ID != b.ID || a.Source != b.Source || strings.Join(a.SourceEventIDs, ",") != strings.Join(b.SourceEventIDs, ",") {
				t.Errorf("%s: 書き込み候補 %d の ID が言語で変わった: %s/%s vs %s/%s", lang, i, a.Source, a.ID, b.Source, b.ID)
			}
		}
		if len(other.NotificationSeen) != len(ja.NotificationSeen) {
			t.Fatalf("%s: 通知の重複判定の記録 = %d 件, want %d", lang, len(other.NotificationSeen), len(ja.NotificationSeen))
		}
		for i := range ja.NotificationSeen {
			if other.NotificationSeen[i].ContentHash != ja.NotificationSeen[i].ContentHash {
				t.Errorf("%s: 通知の重複判定のキーが言語で変わった", lang)
			}
		}
	}
}

// 通知の重複判定のキーは、多言語化する前（本文そのもののハッシュ）と同じ値のまま。
// 更新の前に記録した NotificationSeen が、更新の後もそのまま使われる。
func TestNotificationDedupeKeyIsCompatible(t *testing.T) {
	result := runNormalizeWith(t, []*rawlog.Event{notificationEvent(t, "n1", 0, "k1", "件名", "本文", false)},
		Options{Cutoff: base().Add(60 * min), Language: "en"})
	if len(result.NotificationSeen) != 1 {
		t.Fatalf("重複判定の記録 = %d 件, want 1", len(result.NotificationSeen))
	}
	if got, want := result.NotificationSeen[0].ContentHash, contentHash("アプリ：Gmail\nタイトル：件名\n本文：本文"); got != want {
		t.Errorf("ContentHash = %s, want %s（多言語化する前の値）", got, want)
	}
}

// 取り込みの間に言語を変えても、同じ内容の再通知は1件にまとめる（重複判定のキーが言語に依らない）。
func TestNotificationDedupeAcrossLanguageChange(t *testing.T) {
	first := runNormalizeWith(t, []*rawlog.Event{notificationEvent(t, "n1", 0, "k1", "件名", "本文", false)},
		Options{Cutoff: base().Add(min), Language: "ja"})
	second := runNormalizeWith(t, []*rawlog.Event{notificationEvent(t, "n2", 2*min, "k2", "件名", "本文", false)},
		Options{Cutoff: base().Add(3 * min), Language: "fr", NotificationSeen: first.NotificationSeen})
	if got := proposalsBySource(second, SourceNotification); len(got) != 0 {
		t.Errorf("言語を変えた直後の同じ内容の再通知が記録された: %+v", got)
	}
}

// 持ち越した充電の区間は、閉じる（書く）時点の言語のタイトルで書く。
func TestCarriedChargeTitleUsesCurrentLanguage(t *testing.T) {
	first := runNormalizeWith(t, []*rawlog.Event{
		event(t, "p1", rawlog.EventPower, 0, nil, rawlog.PowerPayload{Charging: true}),
	}, Options{Cutoff: base().Add(10 * min), Language: "ja"})
	if len(first.OpenStates) != 1 {
		t.Fatalf("持ち越し = %d 件, want 1", len(first.OpenStates))
	}
	second := runNormalizeWith(t, []*rawlog.Event{
		event(t, "p2", rawlog.EventPower, 50*min, nil, rawlog.PowerPayload{Charging: false}),
	}, Options{Cutoff: base().Add(60 * min), Language: "de", OpenStates: first.OpenStates})
	charge := proposalsBySource(second, SourceCharge)
	if len(charge) != 1 {
		t.Fatalf("充電 = %d 件, want 1", len(charge))
	}
	if want := i18n.T("de", "RECORD_CHARGE_TITLE"); charge[0].Title != want {
		t.Errorf("タイトル = %q, want %q", charge[0].Title, want)
	}
	if !charge[0].StartTime.Equal(base()) || !charge[0].EndTime.Equal(base().Add(50*time.Minute)) {
		t.Errorf("区間 = %v..%v", charge[0].StartTime, charge[0].EndTime)
	}
}
