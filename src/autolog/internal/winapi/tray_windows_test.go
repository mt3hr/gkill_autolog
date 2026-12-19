//go:build windows

package winapi

import (
	"encoding/binary"
	"testing"
)

// buildICO は大きさだけを持つ .ico を組み立てる（中身は大きさの数字1バイト）。
func buildICO(sizes ...int) []byte {
	header := make([]byte, 6+16*len(sizes))
	binary.LittleEndian.PutUint16(header[2:4], 1)
	binary.LittleEndian.PutUint16(header[4:6], uint16(len(sizes)))
	data := []byte{}
	for i, size := range sizes {
		entry := header[6+16*i : 6+16*(i+1)]
		if size < 256 {
			entry[0], entry[1] = byte(size), byte(size)
		}
		binary.LittleEndian.PutUint32(entry[8:12], 1)
		binary.LittleEndian.PutUint32(entry[12:16], uint32(len(header)+len(data)))
		data = append(data, byte(size%256))
	}
	return append(header, data...)
}

func TestPickICOImage(t *testing.T) {
	ico := buildICO(16, 32, 48, 256)
	cases := []struct {
		want     int
		wantSize int
	}{
		{want: 16, wantSize: 16},
		{want: 20, wantSize: 32},  // 拡大率 125% の小さいアイコン
		{want: 24, wantSize: 32},  // 拡大率 150%
		{want: 64, wantSize: 256}, // 48 より大きいもの
		{want: 512, wantSize: 256},
	}
	for _, c := range cases {
		image, size, err := pickICOImage(ico, c.want)
		if err != nil {
			t.Fatalf("pickICOImage(%d): %v", c.want, err)
		}
		if size != c.wantSize || len(image) != 1 || int(image[0]) != c.wantSize%256 {
			t.Errorf("pickICOImage(%d) = 大きさ %d, want %d", c.want, size, c.wantSize)
		}
	}
	if _, _, err := pickICOImage([]byte("not an icon"), 16); err == nil {
		t.Error("不正な .ico を受け付けた")
	}
}
