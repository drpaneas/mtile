package hw

// DMA0Client identifies the hardware use that owns DMA0 across frames.
// Callers claim or release it with interrupts disabled, or inside an IRQ.
type DMA0Client uint8

const (
	dma0Free DMA0Client = iota
	DMA0ScanlineWindow
	DMA0StereoCue
	DMA0StreamedScore
)

var dma0Client DMA0Client

func ClaimDMA0(client DMA0Client) bool {
	if client == dma0Free || dma0Client != dma0Free && dma0Client != client {
		return false
	}
	dma0Client = client
	return true
}

func ReleaseDMA0(client DMA0Client) bool {
	if client == dma0Free || dma0Client != client {
		return false
	}
	dma0Client = dma0Free
	return true
}

// DMA0OwnedBy reports the current owner. Use it with interrupts disabled or in an IRQ.
func DMA0OwnedBy(client DMA0Client) bool {
	return client != dma0Free && dma0Client == client
}
