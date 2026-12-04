//go:build !tinygo && mtile_mode0_scanline_window

package hw

func InitScanlineWindow() { StopScanlineWindow() }

func PresentScanlineWindow(rows *[ScreenHeight + 1]uint16, inside, outside uint16) bool {
	if !ClaimDMA0(DMA0ScanlineWindow) {
		return false
	}
	SetReg16(WIN0V, 255)
	SetReg16(WININ, GetReg16(WININ)&0x3f00|inside)
	SetReg16(WINOUT, GetReg16(WINOUT)&0x3f00|outside)
	SetReg16(WIN0H, rows[0])
	return true
}

func StopScanlineWindow() { ReleaseDMA0(DMA0ScanlineWindow) }
