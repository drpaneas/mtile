//go:build mtile_mode0 && mtile_scene_banks && mtile_mode0_obj && mtile_mode0_text && !tinygo

package runtime

import "testing"

func TestMode0SceneCounterDigitsMatchDecimalFormat(t *testing.T) {
	// Opaque codes may include shape bits and non-consecutive tile indices.
	digits := [10]uint16{0x8010, 30, 0x8004, 0, 100, 88, 22, 0x800c, 70, 4}
	var tiles [3]uint16
	var buf [16]byte
	for n := 0; n <= 999; n++ {
		size := formatNumber(buf[:], FromInt(n), false)
		if count := sceneCounterTiles(&tiles, n, &digits); count != size {
			t.Fatalf("%d counter length %d, want %d", n, count, size)
		}
		for i, ch := range buf[:size] {
			if want := digits[ch-'0']; tiles[i] != want {
				t.Fatalf("%d digit %d tile = %#x, want %#x", n, i, tiles[i], want)
			}
		}
	}
}
