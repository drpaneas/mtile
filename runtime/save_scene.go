//go:build mtile_scene_banks

package runtime

// Scene groups update every display refresh. Placing the byte loops
// alongside the SRAM reader avoids a ROM-to-WRAM call for every byte.

//go:noinline
//go:section .iwram
func saveReadRecord(slot int, record *saveRecord) { saveReadRecordLoop(slot, record) }

//go:noinline
//go:section .iwram
func saveWriteBody(base int, record *saveRecord) bool { return saveWriteBodyLoop(base, record) }

//go:noinline
//go:section .iwram
func saveCRC(record *saveRecord) uint32 { return saveCRCLoop(record) }
