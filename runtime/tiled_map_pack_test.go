//go:build mtile_mode0 || mtile_tilecanvas

package runtime

import (
	"encoding/binary"
	"reflect"
	"testing"
)

func TestPackedMode0BackgroundSpanUsesLogicalFlagsAndPhysicalWords(t *testing.T) {
	logical := []uint16{0, 2, 3, 4, 1, 8}
	entries := []uint16{0, 7, 1024 | 9, 2048 | 10, 3072 | 9}
	flags := []byte{0, 1, 3, 0, 2}
	for _, offset := range []int{0, 1} {
		destination := make([]byte, 1+2*len(logical))
		for _, mask := range []byte{0, 1, 2} {
			mode0CopyPackedBGSpan(destination[offset:], logical, flags, entries, mask)
			got := make([]uint16, len(logical))
			for i := range got {
				got[i] = binary.LittleEndian.Uint16(destination[offset+2*i:])
			}
			want := []uint16{0, entries[2], entries[3], entries[4], entries[1], 0}
			if mask != 0 {
				for i, id := range logical {
					if int(id) < len(flags) && flags[id]&mask != mask {
						want[i] = 0
					}
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("offset=%d mask=%d: got %v want %v", offset, mask, got, want)
			}
		}
	}
}
