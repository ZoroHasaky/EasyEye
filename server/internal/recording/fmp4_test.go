package recording

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func TestIsSync(t *testing.T) {
	// MediaMTX 实际写出的标志：关键帧 0x00000000，非关键帧 0x00010000
	if !isSync(0x00000000) || isSync(0x00010000) {
		t.Fatal("sync flag interpretation wrong")
	}
	// 标准写法：depends_on=2 的关键帧
	if !isSync(0x02000000) || isSync(0x01010000) {
		t.Fatal("standard flags interpretation wrong")
	}
}

func box(typ string, payload []byte) []byte {
	b := make([]byte, 8, 8+len(payload))
	binary.BigEndian.PutUint32(b, uint32(8+len(payload)))
	copy(b[4:], typ)
	return append(b, payload...)
}

func TestReadBoxHeaderDetectsTruncation(t *testing.T) {
	data := append(box("ftyp", []byte("isom0000")), box("mdat", make([]byte, 100))...)
	r := bytes.NewReader(data[:len(data)-10]) // 最后一个 box 少了 10 字节
	size := int64(r.Len())

	h, err := readBoxHeader(r, 0, size)
	if err != nil || h.typ != "ftyp" || h.size != 16 {
		t.Fatalf("first box: %+v %v", h, err)
	}
	if _, err := readBoxHeader(r, 16, size); !errors.Is(err, errIncomplete) {
		t.Fatalf("want errIncomplete, got %v", err)
	}
	if _, err := readBoxHeader(r, size-4, size); !errors.Is(err, errIncomplete) {
		t.Fatalf("short header: want errIncomplete, got %v", err)
	}
}
