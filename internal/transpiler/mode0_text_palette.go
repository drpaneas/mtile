package transpiler

// Resident variant palettes map physical OBJ slots to logical palette colors.
// Reuse existing visible slots first, then allocate only genuinely missing
// colors. The final hardware bank remains reserved for the system overlay.
func mode0TextPaletteSlots(keys []uint32, palettes []uint8) ([]uint8, []uint8, bool) {
	palettes = append([]uint8(nil), palettes...)
	var wanted [256]bool
	count := 0
	for _, key := range keys {
		if !wanted[byte(key)] {
			wanted[byte(key)] = true
			count++
		}
	}
	if count > 15 {
		return nil, nil, false
	}
	bank := -1
	for base := 0; base < len(palettes); base += 16 {
		// Count unique required colors, rather than repeated physical slots.
		ok := true
		for color, needed := range wanted {
			if needed {
				seen := false
				for slot := 1; slot < 16; slot++ {
					seen = seen || int(palettes[base+slot]) == color
				}
				ok = ok && seen
			}
		}
		if ok {
			bank = base
			break
		}
	}
	if bank < 0 {
		if len(palettes) >= 240 {
			return nil, nil, false
		}
		bank = len(palettes)
		palettes = append(palettes, make([]uint8, 16)...)
		slot := 1
		for color, needed := range wanted {
			if needed {
				palettes[bank+slot] = uint8(color)
				slot++
			}
		}
	}
	slots := make([]uint8, len(keys))
	for i, key := range keys {
		for slot := 1; slot < 16; slot++ {
			if palettes[bank+slot] == byte(key) {
				slots[i] = uint8(bank + slot)
				break
			}
		}
	}
	return palettes, slots, true
}
