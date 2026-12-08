package main

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
)

// stopEventName は常駐を穏やかに止めるためのイベントの名前。
// ホームごとに分ける（試験用のホームで入れた autolog を止めても、本番の常駐を止めない）。
func stopEventName(home string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(home))))
	return `Local\gkill_autolog_stop_` + hex.EncodeToString(sum[:8])
}
