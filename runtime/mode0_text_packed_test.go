//go:build mtile_mode0 && mtile_mode0_text && mtile_mode0_obj

package runtime

import (
	"bytes"
	"sort"
	"testing"
	"unicode/utf8"

	"github.com/drpaneas/mtile/runtime/hw"
)

func packedTextHardwarePixels(c *Context) []byte {
	out := make([]byte, ScreenWidth*ScreenHeight)
	dimensions := [3][4][2]int{{{8, 8}, {16, 16}, {32, 32}, {64, 64}}, {{16, 8}, {32, 8}, {32, 16}, {64, 32}}, {{8, 16}, {8, 32}, {16, 32}, {32, 64}}}
	for slot := 127; slot >= 0; slot-- {
		a0 := hw.GetReg16(hw.OAM + uintptr(slot*8))
		if a0&0x200 != 0 {
			continue
		}
		a1 := hw.GetReg16(hw.OAM + uintptr(slot*8+2))
		a2 := hw.GetReg16(hw.OAM + uintptr(slot*8+4))
		shape, size := int(a0>>14), int(a1>>14)
		if shape > 2 {
			continue
		}
		w, h := dimensions[shape][size][0], dimensions[shape][size][1]
		x, y := int(a1&511), int(a0&255)
		if x >= 240 {
			x -= 512
		}
		if y >= 160 {
			y -= 256
		}
		for py := 0; py < h; py++ {
			for px := 0; px < w; px++ {
				dx, dy := x+px, y+py
				if dx < 0 || dy < 0 || dx >= 240 || dy >= 160 {
					continue
				}
				pixel := (py/8*(w/8)+px/8)*64 + (py%8)*8 + px%8
				address := hw.OBJVRAM + uintptr(int(a2&1023)*32+pixel/2)
				word := hw.ReadVRAM32(address &^ 3)
				color := byte(word>>uint((address&3)*8+(uintptr(pixel)&1)*4)) & 15
				if color == 0 {
					continue
				}
				physical := int(a2>>12)*16 + int(color)
				out[dy*240+dx] = c.cart.PoseOBJPalettes[physical]
			}
		}
	}
	return out
}

func textBitmapOracle(out []byte, font *Font, text string, x, y int, color byte) {
	left := max(x, 0)
	for len(text) > 0 {
		ch, n := utf8.DecodeRuneInString(text)
		text = text[n:]
		if x+font.CharAdvance() > 240 && x > left {
			x, y = left, y+10
		}
		for col, bits := range font.Columns(ch) {
			for row := 0; row < 10; row++ {
				px, py := x+col, y+row
				if px >= 0 && py >= 0 && px < 240 && py < 160 && bits&(1<<uint(row)) != 0 {
					out[py*240+px] = color
				}
			}
		}
		x += font.CharAdvance()
	}
}

func TestMode0PackedTextSelectedFontPixelsAndBatchOrder(t *testing.T) {
	custom := *DefaultFont()
	custom.ASCII['A'-32][5] |= 512
	narrow, wide := custom, custom
	narrow.Advance, wide.Advance = 4, 12
	for _, font := range []*Font{DefaultFont(), Pico8Font(), InternationalFont(), &custom, &narrow, &wide} {
		for _, origin := range [][2]int{{0, 0}, {-3, -4}, {228, 144}, {235, 50}} {
			hw.ResetForTest()
			c := newMode0TestContext(t, 8, 8, 1, 1, make([]byte, 64), []uint16{0}, []byte{0})
			c.SetFont(font)
			c.cart.PoseOBJPalettes = make([]uint8, 16)
			c.cart.PoseOBJPalettes[1], c.cart.PoseOBJPalettes[2], c.cart.PoseOBJPalettes[3] = 7, 11, 175
			colors := make([]uint8, 256)
			colors[7], colors[11], colors[175] = 1, 2, 3
			var keys []uint32
			chars := []rune(" AgΩGrüßeABDETHS:12lo")
			unique := map[uint32]bool{}
			for _, ch := range chars {
				for _, color := range []byte{7, 11, 175} {
					key := Mode0TextGlyphKey(ch, color)
					if !unique[key] {
						unique[key] = true
						keys = append(keys, key)
					}
				}
			}
			sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
			if !c.ConfigureMode0PackedText(make([]uint32, 240*16), make([]uint32, 4800), colors, keys, BuildMode0TextRows(font, keys, colors)) {
				t.Fatal("configure")
			}
			for frame := 0; frame < 2; frame++ {
				c.BeginRenderFrame()
				c.Cls(0)
				want := make([]byte, 240*160)
				x, y := origin[0], origin[1]
				for _, line := range []struct {
					text  string
					x, y  int
					color byte
				}{{"AgΩ Grüße", x, y, 7}, {"AB", x + 6, y + 3, 175}, {"DEATHS: 12", 50, 72, 11}} {
					old := c.BeginMode0TextGroup(1)
					c.PrintStaticV(c.InternStatic(line.text), IntVal(line.x), IntVal(line.y), IntVal(int(line.color)))
					c.EndMode0TextGroup(old)
					textBitmapOracle(want, font, line.text, line.x, line.y, line.color)
				}
				c.PrepareRender()
				c.PresentRender()
				got := packedTextHardwarePixels(c)
				if !bytes.Equal(got, want) {
					for i := range want {
						if got[i] != want[i] {
							t.Fatalf("origin%v frame%d pixel%d,%d=%d want%d", origin, frame, i%240, i/240, got[i], want[i])
						}
					}
				}
			}
		}
	}
}

func TestMode0TextSurfacePlanIsLegalAndMonotone(t *testing.T) {
	for width := 1; width <= 240; width++ {
		for height := 1; height <= 160; height++ {
			w, h, n, tiles := Mode0TextSurfacePlan(width, height)
			if _, _, ok := mode0PoseShape(w, h); !ok {
				t.Fatalf("illegal %dx%d", w, h)
			}
			if n != (width+w-1)/w*((height+h-1)/h) || tiles != n*w*h/128 {
				t.Fatal("allocation drift")
			}
			if width > 1 {
				_, _, _, pt := Mode0TextSurfacePlan(width-1, height)
				if Mode0TextSurfaceObjectBound(width-1, height) > Mode0TextSurfaceObjectBound(width, height) || pt > tiles {
					t.Fatalf("width monotonicity %dx%d", width, height)
				}
			}
			if height > 1 {
				_, _, _, pt := Mode0TextSurfacePlan(width, height-1)
				if Mode0TextSurfaceObjectBound(width, height-1) > Mode0TextSurfaceObjectBound(width, height) || pt > tiles {
					t.Fatalf("height monotonicity %dx%d", width, height)
				}
			}
		}
	}
}

func TestMode0PackedTextPreparesOnlyTheInactiveBank(t *testing.T) {
	hw.ResetForTest()
	c := newMode0TestContext(t, 8, 8, 1, 1, make([]byte, 64), []uint16{0}, []byte{0})
	colors := make([]uint8, 256)
	colors[7] = 1
	keys := []uint32{Mode0TextGlyphKey('A', 7), Mode0TextGlyphKey('B', 7)}
	if !c.ConfigureMode0PackedText(make([]uint32, 64*16), make([]uint32, 4800), colors, keys, BuildMode0TextRows(c.font, keys, colors)) {
		t.Fatal("configure")
	}
	active := hw.OBJVRAM + uintptr(c.mode0TextBase*64)
	hw.SetReg32(active, 0xdeadbeef)
	oldOAM := hw.GetReg16(hw.OAM)
	c.BeginRenderFrame()
	c.Cls(0)
	c.PrintStaticV(c.InternStatic("A"), IntVal(10), IntVal(20), IntVal(7))
	c.PrepareRender()
	if hw.ReadVRAM32(active) != 0xdeadbeef {
		t.Fatal("PrepareRender changed the displayed text bank")
	}
	if hw.GetReg16(hw.OAM) != oldOAM {
		t.Fatal("PrepareRender changed displayed OAM")
	}
	inactive := hw.OBJVRAM + uintptr(c.mode0TextRenderBase()*64)
	before := make([]uint32, c.mode0TextUsed)
	for i := range before {
		before[i] = hw.ReadVRAM32(inactive + uintptr(i*4))
	}
	c.PresentRender()
	if c.mode0TextDisplayBank != 1 {
		t.Fatal("VBlank did not select the prepared bank")
	}
	c.BeginRenderFrame()
	c.Cls(0)
	c.PrintStaticV(c.InternStatic("B"), IntVal(10), IntVal(20), IntVal(7))
	c.PrepareRender()
	for i, v := range before {
		if hw.ReadVRAM32(inactive+uintptr(i*4)) != v {
			t.Fatal("next frame overwrote the displayed bank")
		}
	}
}

func BenchmarkMode0PackedSelectedFontPrint(b *testing.B) {
	var c Context
	c.SetFont(InternationalFont())
	c.ensureDrawState()
	colors := make([]uint8, 256)
	colors[7] = 1
	keys := []uint32{}
	for ch := rune(32); ch <= 126; ch++ {
		keys = append(keys, Mode0TextGlyphKey(ch, 7))
	}
	for _, g := range InternationalFont().Extra {
		keys = append(keys, Mode0TextGlyphKey(g.Codepoint, 7))
	}
	c.ConfigureMode0PackedText(make([]uint32, 240*16), make([]uint32, 4800), colors, keys, BuildMode0TextRows(InternationalFont(), keys, colors))
	text := []byte("DEATHS: 123 Grüße Ω")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.mode0ObjectCount = 0
		c.beginMode0Text()
		c.hardwarePrintPackedBytes(text, IntVal(20), IntVal(20), IntVal(7))
		c.flushMode0Text()
	}
}
