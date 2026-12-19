package main

import (
	"testing"
	"time"
)

// --until-now の後にデフォルトの上限（直近の午前4時）で取り込むと、上限がカーソルより前に来る。
// そのときは取り込みを行わない（カーソルを巻き戻さず、持ち越しも上書きしない）。
func TestCutoffNotAhead(t *testing.T) {
	// テストの固定時刻（合成値）
	base := time.Date(2026, 1, 10, 4, 0, 0, 0, time.UTC)

	cases := []struct {
		name      string
		cutoff    time.Time
		from      time.Time
		cursor    time.Time
		hasCursor bool
		want      bool
	}{
		{
			name:      "上限がカーソルより先なら取り込む",
			cutoff:    base.Add(2 * time.Hour),
			from:      base,
			cursor:    base,
			hasCursor: true,
			want:      false,
		},
		{
			name:      "until-now の後の午前4時の取り込みは止める",
			cutoff:    base,
			from:      base.Add(10 * time.Hour),
			cursor:    base.Add(10 * time.Hour),
			hasCursor: true,
			want:      true,
		},
		{
			name:      "上限とカーソルが同じなら止める（読む範囲が空）",
			cutoff:    base,
			from:      base,
			cursor:    base,
			hasCursor: true,
			want:      true,
		},
		{
			name:      "低水位マークで from が下がっていても、上限がカーソルに届かなければ止める",
			cutoff:    base,
			from:      base.Add(-3 * time.Hour),
			cursor:    base.Add(10 * time.Hour),
			hasCursor: true,
			want:      true,
		},
		{
			name:      "低水位マークがあり上限がカーソルを越えるなら取り込む",
			cutoff:    base.Add(12 * time.Hour),
			from:      base.Add(-3 * time.Hour),
			cursor:    base.Add(10 * time.Hour),
			hasCursor: true,
			want:      false,
		},
		{
			name:      "カーソルが無い初回は from だけで決める",
			cutoff:    base,
			from:      base.AddDate(0, 0, -7),
			hasCursor: false,
			want:      false,
		},
		{
			name:      "--since を明示したら位置では止めない（from より先なら取り込む）",
			cutoff:    base,
			from:      base.Add(-24 * time.Hour),
			cursor:    base.Add(10 * time.Hour),
			hasCursor: false,
			want:      false,
		},
		{
			name:      "--since が上限以降なら止める",
			cutoff:    base,
			from:      base.Add(time.Hour),
			hasCursor: false,
			want:      true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := cutoffNotAhead(c.cutoff, c.from, c.cursor, c.hasCursor); got != c.want {
				t.Fatalf("cutoffNotAhead() = %v, want %v", got, c.want)
			}
		})
	}
}
