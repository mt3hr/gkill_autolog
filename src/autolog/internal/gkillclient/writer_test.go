package gkillclient

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/ledger"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/normalize"
	"github.com/mt3hr/gkill_autolog/src/autolog/internal/rawlog"
)

// newTestWriter はテスト用サーバへ書き込む Writer と、呼ばれた API のパス記録を作る。
func newTestWriter(t *testing.T, ledgerDB *ledger.Ledger) (*Writer, *[]string) {
	t.Helper()

	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			writeJSON(t, w, map[string]any{"session_id": "session-1"})
			return
		}
		calls = append(calls, r.URL.Path)
		writeJSON(t, w, map[string]any{})
	}))
	t.Cleanup(server.Close)

	client := newTestClient(t, server)
	resolve := func(rawlog.Device) (*Client, error) { return client, nil }
	writer := NewWriter(resolve, ledgerDB, slog.New(slog.DiscardHandler), WriteOptions{})
	return writer, &calls
}

func timeIsProposal(id string, eventIDs []string) normalize.Proposal {
	return sourcedTimeIsProposal(id, normalize.SourceWindow, eventIDs)
}

func sourcedTimeIsProposal(id, source string, eventIDs []string) normalize.Proposal {
	start, end := fixedTime.Add(-time.Hour), fixedTime
	return normalize.Proposal{
		ID:             id,
		Kind:           normalize.KindTimeIs,
		Device:         rawlog.Device("Phone"),
		Source:         source,
		SourceEventIDs: eventIDs,
		Title:          "Chrome",
		StartTime:      &start,
		EndTime:        &end,
	}
}

func kmemoProposal(id string, eventIDs []string) normalize.Proposal {
	related := fixedTime
	return normalize.Proposal{
		ID:             id,
		Kind:           normalize.KindKmemo,
		Device:         rawlog.Device("Phone"),
		Source:         normalize.SourceNotification,
		SourceEventIDs: eventIDs,
		Content:        "アプリ：Gmail\nタイトル：件名",
		RelatedTime:    &related,
	}
}

// カーソルの引き戻しで確定済み区間の断片が別 id で再構成されても、
// 元イベントがすべて書き込み済みなら書き込まないこと。
// 一部だけが書き込み済みの区間 (遅れて届いたイベントによる延長) も、
// 区間系の収集元では重複登録になるため書き込まないこと。
func TestWriteAllSkipsFragmentsOfWrittenProposals(t *testing.T) {
	ledgerDB, err := ledger.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledgerDB.Close()

	writer, calls := newTestWriter(t, ledgerDB)
	ctx := context.Background()

	// 1回目: 全体の区間を書き込む。
	stats, err := writer.WriteAll(ctx, []normalize.Proposal{
		timeIsProposal("p-full", []string{"a1", "a2"}),
	})
	if err != nil {
		t.Fatalf("WriteAll(1回目): %v", err)
	}
	if stats.Written != 1 {
		t.Fatalf("1回目の書き込み = %d, want 1", stats.Written)
	}

	// 2回目: 部分再読による断片(a2 だけ)と、遅れて届いたイベントで延びた区間(a2+a3)。
	// どちらも書くと p-full と同じ時間帯の TimeIs が重複するため書かない。
	stats, err = writer.WriteAll(ctx, []normalize.Proposal{
		timeIsProposal("p-fragment", []string{"a2"}),
		timeIsProposal("p-extended", []string{"a2", "a3"}),
	})
	if err != nil {
		t.Fatalf("WriteAll(2回目): %v", err)
	}
	if stats.Skipped != 1 {
		t.Errorf("書き込み履歴で除外 = %d, want 1 (断片は書かない)", stats.Skipped)
	}
	if stats.Overlapped != 1 {
		t.Errorf("重なりで除外 = %d, want 1 (延長は書かない)", stats.Overlapped)
	}
	if stats.Written != 0 {
		t.Errorf("書き込み = %d, want 0", stats.Written)
	}

	// まったく別のイベントからの書き込み候補は通る。
	stats, err = writer.WriteAll(ctx, []normalize.Proposal{
		timeIsProposal("p-new", []string{"b1", "b2"}),
	})
	if err != nil {
		t.Fatalf("WriteAll(3回目): %v", err)
	}
	if stats.Written != 1 {
		t.Errorf("書き込み = %d, want 1 (新しい観測だけの書き込み候補は書く)", stats.Written)
	}

	// API 呼び出しは 2 回 (1回目の p-full と 3回目の p-new)。タグ付けを除いて数える。
	timeisCalls := 0
	for _, path := range *calls {
		if path == "/api/add_timeis" {
			timeisCalls++
		}
	}
	if timeisCalls != 2 {
		t.Errorf("add_timeis の回数 = %d, want 2", timeisCalls)
	}
}

// 一部重複の扱いは収集元で異なること。
//   - 接続系: 観測の切れ目マーカーを複数区間が共有するので、一部重複でも書く
//   - 通知 (Kmemo): 同じ通知の更新の並びが重なるのは正しいので、一部重複でも書く
func TestWriteAllPartialOverlapPolicies(t *testing.T) {
	ledgerDB, err := ledger.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledgerDB.Close()

	writer, _ := newTestWriter(t, ledgerDB)
	ctx := context.Background()

	// Wi-Fi A の区間が marker (m1) で閉じて書かれたあと、
	// Wi-Fi B の区間が同じ marker を共有して閉じる。B は書けること。
	stats, err := writer.WriteAll(ctx, []normalize.Proposal{
		sourcedTimeIsProposal("p-wifi-a", normalize.SourceWifi, []string{"c1", "m1"}),
	})
	if err != nil {
		t.Fatalf("WriteAll(Wi-Fi A): %v", err)
	}
	if stats.Written != 1 {
		t.Fatalf("Wi-Fi A の書き込み = %d, want 1", stats.Written)
	}
	stats, err = writer.WriteAll(ctx, []normalize.Proposal{
		sourcedTimeIsProposal("p-wifi-b", normalize.SourceWifi, []string{"c2", "m1"}),
	})
	if err != nil {
		t.Fatalf("WriteAll(Wi-Fi B): %v", err)
	}
	if stats.Written != 1 || stats.Overlapped != 0 {
		t.Errorf("Wi-Fi B: written=%d overlapped=%d, want 1/0 (marker の共有は正常)", stats.Written, stats.Overlapped)
	}

	// 通知: 更新の並びの前半が書かれたあと、続きの更新を含む書き込み候補も書けること。
	stats, err = writer.WriteAll(ctx, []normalize.Proposal{
		kmemoProposal("p-notif-first", []string{"n1", "n2"}),
	})
	if err != nil {
		t.Fatalf("WriteAll(通知1): %v", err)
	}
	if stats.Written != 1 {
		t.Fatalf("通知1の書き込み = %d, want 1", stats.Written)
	}
	stats, err = writer.WriteAll(ctx, []normalize.Proposal{
		kmemoProposal("p-notif-updated", []string{"n1", "n2", "n3"}),
	})
	if err != nil {
		t.Fatalf("WriteAll(通知2): %v", err)
	}
	if stats.Written != 1 || stats.Overlapped != 0 {
		t.Errorf("通知2: written=%d overlapped=%d, want 1/0 (更新列の続きは書く)", stats.Written, stats.Overlapped)
	}
}

// 書き込みは成功したのに書き込み履歴へ記録する前に異常終了した、という再試行でも、
// 同じ書き込み候補からは同じ Kyou ID が送られること。gkill は同じ ID の追加を
// 断るので、同じ ID で送り直しても Kyou は増えない。
func TestKyouIDIsDeterministicAcrossRetries(t *testing.T) {
	var ids []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			writeJSON(t, w, map[string]any{"session_id": "session-1"})
			return
		}
		if r.URL.Path == "/api/add_timeis" {
			var body struct {
				TimeIs struct {
					ID string `json:"id"`
				} `json:"timeis"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("リクエストを読めない: %v", err)
			}
			ids = append(ids, body.TimeIs.ID)
		}
		writeJSON(t, w, map[string]any{})
	}))
	t.Cleanup(server.Close)

	client := newTestClient(t, server)
	resolve := func(rawlog.Device) (*Client, error) { return client, nil }
	proposal := timeIsProposal("p-retry", []string{"e1"})

	for range 2 {
		// 書き込み履歴を毎回新しくして「記録できないまま再試行した」状況を作る。
		ledgerDB, err := ledger.Open(filepath.Join(t.TempDir(), "ledger.db"))
		if err != nil {
			t.Fatalf("ledger.Open: %v", err)
		}
		writer := NewWriter(resolve, ledgerDB, slog.New(slog.DiscardHandler), WriteOptions{})
		if _, err := writer.WriteAll(context.Background(), []normalize.Proposal{proposal}); err != nil {
			t.Fatalf("WriteAll: %v", err)
		}
		ledgerDB.Close()
	}

	if len(ids) != 2 {
		t.Fatalf("add_timeis の回数 = %d, want 2", len(ids))
	}
	if ids[0] == "" || ids[0] != ids[1] {
		t.Errorf("Kyou ID が毎回同じ値にならない: %q vs %q", ids[0], ids[1])
	}
	if _, err := uuid.Parse(ids[0]); err != nil {
		t.Errorf("Kyou ID が UUID の形式でない: %q (%v)", ids[0], err)
	}
}

// 時間切れの後に取得を省いて書けた URLog は、失敗に数えず書き込み履歴へ記録すること。
// 失敗に数えると、取り込みの開始位置がその手前へ戻され、次の取り込みでも同じ URL を送る。
func TestWriteAllRecordsURLogAfterTimeout(t *testing.T) {
	ledgerDB, err := ledger.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledgerDB.Close()

	var urlogRequests atomic.Int32
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			writeJSON(t, w, map[string]any{"session_id": "session-1"})
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("failed to decode request: %v", err)
			return
		}
		if r.URL.Path == "/api/add_urlog" {
			urlogRequests.Add(1)
			if body["skip_fetch_metadata"] != true {
				<-release
				return
			}
		}
		writeJSON(t, w, map[string]any{})
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	client := newShortTimeoutClient(t, server)
	writer := NewWriter(func(rawlog.Device) (*Client, error) { return client, nil },
		ledgerDB, slog.New(slog.DiscardHandler), WriteOptions{})

	related := fixedTime
	proposals := []normalize.Proposal{{
		ID:             "p-url",
		Kind:           normalize.KindURLog,
		Device:         rawlog.Device("Phone"),
		Source:         normalize.SourceBrowser,
		SourceEventIDs: []string{"v1"},
		URL:            "https://example.com/slow",
		Title:          "Example",
		RelatedTime:    &related,
	}}

	stats, err := writer.WriteAll(context.Background(), proposals)
	if err != nil {
		t.Fatalf("WriteAll(1回目): %v", err)
	}
	if stats.Written != 1 || stats.Failed != 0 || len(stats.FailedProposalIDs) != 0 {
		t.Errorf("1回目 = %+v, want 書き込み1・失敗0", stats)
	}

	// 2回目の取り込みでは送らない。
	stats, err = writer.WriteAll(context.Background(), proposals)
	if err != nil {
		t.Fatalf("WriteAll(2回目): %v", err)
	}
	if stats.Skipped != 1 {
		t.Errorf("2回目の除外 = %d, want 1", stats.Skipped)
	}
	if got := urlogRequests.Load(); got != 2 {
		t.Errorf("add_urlog の呼び出し回数 = %d, want 2（1回目の取り込みの送信と送り直し）", got)
	}
}
