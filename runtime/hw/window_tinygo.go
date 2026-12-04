//go:build tinygo && mtile_mode0_scanline_window

package hw

import (
	"runtime/interrupt"
	"unsafe"
)

const (
	window0FullHeight = 255
	windowHBlankDMA   = (2 << 5) | (1 << 9) | (2 << 12) | (1 << 15)
)

var activeWindowRows *[ScreenHeight + 1]uint16

func InitScanlineWindow() {
	StopScanlineWindow()
	enableDisplayClock()
}

// PresentScanlineWindow publishes a complete, immutable set of visible rows.
// It is called only by the guarded Mode 0 VBlank commit. One spare row covers
// the DMA request at the end of the last visible line.
func PresentScanlineWindow(rows *[ScreenHeight + 1]uint16, inside, outside uint16) bool {
	state := interrupt.Disable()
	if !ClaimDMA0(DMA0ScanlineWindow) {
		interrupt.Restore(state)
		return false
	}
	activeWindowRows = rows
	SetReg16(WIN0V, window0FullHeight)
	SetReg16(WININ, GetReg16(WININ)&0x3f00|inside)
	SetReg16(WINOUT, GetReg16(WINOUT)&0x3f00|outside)
	displayWindowVBlank()
	interrupt.Restore(state)
	return true
}

func StopScanlineWindow() {
	state := interrupt.Disable()
	activeWindowRows = nil
	if ReleaseDMA0(DMA0ScanlineWindow) {
		SetReg16(DMA0CNT+2, 0)
	}
	interrupt.Restore(state)
}

// Re-arm even when the renderer retains its last presented frame. The DMA
// source advances during scanout and must start over on every display scan.
func displayWindowVBlank() {
	rows := activeWindowRows
	if rows == nil {
		return
	}
	SetReg16(DMA0CNT+2, 0)
	SetReg16(WIN0H, rows[0])
	SetReg32(DMA0SAD, uint32(uintptr(unsafe.Pointer(&rows[1]))))
	SetReg32(DMA0DAD, uint32(WIN0H))
	SetReg16(DMA0CNT, 1)
	SetReg16(DMA0CNT+2, windowHBlankDMA)
}
