//go:build !mtile_scene_banks

package runtime

// Preserve the IWRAM budget of standalone cartridges.

func saveReadRecord(slot int, record *saveRecord) { saveReadRecordLoop(slot, record) }

func saveWriteBody(base int, record *saveRecord) bool { return saveWriteBodyLoop(base, record) }

func saveCRC(record *saveRecord) uint32 { return saveCRCLoop(record) }
