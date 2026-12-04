package transpiler

import (
	"fmt"
	"sort"

	"github.com/drpaneas/mtile/internal/luaparser"
)

// SceneBGCapacity returns the number of 8bpp tiles below the 64x32 BG screens.
func SceneBGCapacity(layers int) int { return (32 - 2*layers) * 32 }

// SceneBGOwner identifies a tile by scene index and logical sheet ID.
type SceneBGOwner struct{ Scene, Tile int }

// SceneBGUsage describes the candidate resident bank for the entire group.
// Required includes tile zero and private animation slots. It can exceed
// Capacity, or be zero if the group cannot be analyzed as a fixed bank.
// Used counts physical slots and Swaps counts those with alternate contents.
// Scene is the index responsible for Reason, or -1 for a group-wide reason.
type SceneBGUsage struct {
	Shared             bool
	Required, Capacity int
	Used, Swaps        int
	Uploads            []int           // 64-byte BG character tiles uploaded on entry, in scene order.
	FirstSwap          [2]SceneBGOwner // Two examples from physical slot 1 when Swaps > 0.
	Scene              int
	Reason             string
}

// SceneBackgrounds defers the BG constants of each bank until the linker
// knows how much character VRAM is left below the group's screen blocks.
type SceneBackgrounds struct {
	banks []sceneBackground
}

type sceneBackground struct {
	independent mode0BackgroundPlan
	fullTiles   int // Independent entry upload, including blank slot zero.
	layers      int
	tiles       [][64]byte
	reason      string
	pinned      map[int]struct{}
}

// AnalyzeSceneBackground collects a bank from the editor's current source
// and BG assets. Only the map contract and BG resources are checked here.
// A successful count is independent of the rest of the cartridge diagnostics.
func AnalyzeSceneBackground(sourceName, source string, opts Options) (RendererReport, error) {
	var report RendererReport
	chunk, err := luaparser.ParseString(sourceName, source)
	if err != nil {
		return report, err
	}
	restore, err := lowerConstants(chunk, opts.Palette)
	defer restore()
	if err != nil {
		return report, err
	}
	plan, err := validateMapContract(chunk, opts)
	if err != nil {
		return report, err
	}
	pixels, ok := checkedProduct(opts.SheetW, opts.SheetH)
	if !ok || opts.SheetW <= 0 || opts.SheetH <= 0 || opts.SheetW%8 != 0 || opts.SheetH%8 != 0 || pixels/64 > 65536 || (len(opts.Sheet) != 0 && len(opts.Sheet) != pixels) {
		return report, fmt.Errorf("invalid scene sheet dimensions")
	}
	if chunkCallsBuiltin(chunk, "sset") {
		return report, fmt.Errorf("sset() requires a writable sheet")
	}
	opts.Mode0Layers = mapMaskCount(plan.drawMask)
	report.Mode0Layers = opts.Mode0Layers
	report.SceneSpriteCount = pixels / 64
	pinned, err := checkedMode0BackgroundTargets(chunk, opts)
	if err != nil {
		return report, err
	}
	if opts.Mode0Layers > 0 {
		report.SceneBGTileCount = report.SceneSpriteCount
		limit := SceneBGCapacity(opts.Mode0Layers)
		if report.SceneBGTileCount > limit {
			packed := packMode0Background(opts.Sheet, opts.SheetW/8, opts.SheetH/8, limit, pinned)
			if packed == nil {
				return report, fmt.Errorf("scene background exceeds %d slots", limit)
			}
			report.SceneBGTileCount = len(packed.words) / 16
		}
	}
	if opts.SceneBackgrounds != nil {
		g := generator{opts: opts, chunk: chunk, spriteN: report.SceneSpriteCount, sceneBGTileCount: report.SceneBGTileCount}
		g.compactSheet()
		g.collectSceneBackground(mode0BackgroundPlan{}, pinned)
	}
	return report, nil
}

func (g *generator) collectSceneBackground(plan mode0BackgroundPlan, pinned map[int]struct{}) {
	bank := sceneBackground{independent: plan, fullTiles: g.sceneBGTileCount, layers: g.opts.Mode0Layers}
	switch {
	case g.opts.Mode0Layers == 0 || g.spriteN == 0:
		bank.reason = "has no background"
	case chunkCallsBuiltin(g.chunk, "mset"):
		bank.reason = "uses mset()"
	default:
		// Scene BG pixels are only observable through the map and through
		// bgcopy/bganim destinations. Their sources, sget and OBJ poses
		// still read the original sheet. A writable map could name any ID.
		bank.pinned = pinned
		used := make([]bool, g.spriteN)
		for _, id := range g.opts.Map {
			if int(id) < len(used) {
				used[id] = true
			}
		}
		bank.tiles = make([][64]byte, g.spriteN)
		for id, slot := range g.sheetIndex {
			_, pinned := bank.pinned[id]
			if id == 0 || slot == 0 || (!used[id] && !pinned) {
				continue
			}
			start := (int(slot) - 1) * 64
			copy(bank.tiles[id][:], g.sheetCompact[start:start+64])
		}
	}
	group := g.opts.SceneBackgrounds
	group.banks = append(group.banks, bank)
}

func renderSceneBackground(b *sourceBuilder, p mode0BackgroundPlan) {
	b.line("//go:section .rodata")
	b.line(fmt.Sprintf("var sceneBackgroundROM = [%d]uint32{%s}", len(p.words), u32Literal(p.words, len(p.words))))
	b.line("//go:section .rodata")
	b.line(fmt.Sprintf("var sceneBGEntriesROM = [%d]uint16{%s}", len(p.entries), u16Literal(p.entries, len(p.entries))))
}

// Link finishes every bank's declarations. A non-nil result gives the
// number of tiles in each scene's restore prefix.
func (g *SceneBackgrounds) Link(sources []string, capacity int) []int {
	restore, _ := g.LinkWithUsage(sources, capacity)
	return restore
}

// LinkWithUsage emits the selected banks and reports the decision to the build log.
func (g *SceneBackgrounds) LinkWithUsage(sources []string, capacity int) ([]int, SceneBGUsage) {
	shared, restore, usage := g.pack(capacity, true)
	for i, bank := range g.banks {
		p := bank.independent
		if shared != nil {
			p = shared[i]
		}
		var b sourceBuilder
		renderSceneBackground(&b, p)
		sources[i] += b.String()
	}
	return restore, usage
}

// Usage runs the linker's planner without creating ROM words or map entries.
func (g *SceneBackgrounds) Usage(capacity int) SceneBGUsage {
	_, _, usage := g.pack(capacity, false)
	return usage
}

func (g *SceneBackgrounds) pack(capacity int, emit bool) ([]mode0BackgroundPlan, []int, SceneBGUsage) {
	usage := SceneBGUsage{Capacity: capacity, Scene: -1}
	if len(g.banks) < 2 {
		usage.Reason = "needs multiple scenes"
		return nil, nil, usage
	}
	usage.Uploads = make([]int, len(g.banks))
	for i, bank := range g.banks {
		usage.Uploads[i] = bank.fullTiles
	}
	for i, bank := range g.banks {
		if bank.reason != "" {
			usage.Scene, usage.Reason = i, bank.reason
			return nil, nil, usage
		}
	}
	packer := newMode0TilePacker()
	tiles := []sceneBGTile{{resident: true}} // Tile zero is always blank.
	var refs [][]mode0TileRef
	if emit {
		refs = make([][]mode0TileRef, len(g.banks))
		for b, bank := range g.banks {
			refs[b] = make([]mode0TileRef, len(bank.tiles))
		}
	}
	// Private animation slots precede immutable tiles, keeping the restore
	// prefix short. Preserve scene and ID order, even for mirrored matches.
	overlap := false
	for _, private := range []bool{true, false} {
		for b, bank := range g.banks {
			for id := 1; id < len(bank.tiles); id++ {
				if _, pinned := bank.pinned[id]; pinned != private {
					continue
				}
				ref := packer.add(bank.tiles[id], private)
				if ref.index == len(tiles) {
					tiles = append(tiles, sceneBGTile{scene: b, id: id, mutable: private, slot: ref.index})
				} else if ref.index != 0 && tiles[ref.index].scene != b {
					tiles[ref.index].resident = true
					overlap = true
				}
				if emit {
					refs[b][id] = ref
				}
			}
		}
	}
	usage.Required = len(tiles)
	if !overlap {
		usage.Reason = "no shared artwork"
		return nil, nil, usage
	}
	if excess := len(tiles) - capacity; excess > 0 {
		usage.Swaps = assignSceneBGSwaps(tiles, g.banks, excess)
		if usage.Swaps == 0 {
			usage.Reason = "insufficient scene-exclusive tiles"
			return nil, nil, usage
		}
		usage.FirstSwap = firstSwapOwners(tiles)
	}
	usage.Shared = true
	usage.Used = min(len(tiles), capacity)
	// The DMA skips blank slot zero and ends at the last swap or writable
	// tile in this scene, including any intervening slots.
	clear(usage.Uploads)
	for _, tile := range tiles[1:] {
		if tile.mutable || tile.slot <= usage.Swaps {
			usage.Uploads[tile.scene] = max(usage.Uploads[tile.scene], tile.slot)
		}
	}
	if !emit {
		return nil, nil, usage
	}
	plans := make([]mode0BackgroundPlan, len(g.banks))
	restore := make([]int, len(g.banks))
	for i, count := range usage.Uploads {
		if count > 0 {
			restore[i] = count + 1
		}
	}
	plans[0].words = make([]uint32, usage.Used*16)
	for _, tile := range tiles[1:] {
		words := tileWords(g.banks[tile.scene].tiles[tile.id])
		copy(plans[0].words[tile.slot*16:], words[:])
	}
	if usage.Swaps > 0 {
		// Only the boot scene stores the entire bank. Other scenes upload
		// their own prefixes from ROM. No previous-scene tracking is needed.
		for b := 1; b < len(plans); b++ {
			plans[b].words = append([]uint32(nil), plans[0].words[:restore[b]*16]...)
		}
		for _, tile := range tiles[1:] {
			if tile.slot <= usage.Swaps {
				words := tileWords(g.banks[tile.scene].tiles[tile.id])
				copy(plans[tile.scene].words[tile.slot*16:], words[:])
			}
		}
	}
	for b, entries := range refs {
		plans[b].entries = make([]uint16, len(entries))
		for id, ref := range entries {
			plans[b].entries[id] = uint16(tiles[ref.index].slot) | ref.flips
		}
	}
	return plans, restore, usage
}

type sceneBGTile struct {
	scene, id, slot int
	mutable         bool
	resident        bool // Immutable artwork seen by multiple scenes.
}

func firstSwapOwners(tiles []sceneBGTile) (owners [2]SceneBGOwner) {
	n := 0
	for _, t := range tiles {
		if t.slot != 1 {
			continue
		}
		owners[n] = SceneBGOwner{Scene: t.scene, Tile: t.id}
		n++
		if n == len(owners) {
			if owners[0].Scene > owners[1].Scene {
				owners[0], owners[1] = owners[1], owners[0]
			}
			break
		}
	}
	return owners
}

// Estimate the other BG work on entry in units of a 64-byte ROM upload.
// Use the presenter's 9,000 cycles per dirty screen and BG copy allowance.
// A sequential tile DMA measured about 96 cycles. This only ranks layouts:
// actual scroll, OBJ, palette and audio work still determine the deadline.
func (b sceneBackground) entryWeight() int {
	cycles := 9000 * b.layers
	if n := len(b.pinned); n != 0 {
		cycles += 1000 + 320*n
	}
	const tileCycles = 96
	return (cycles + tileCycles/2) / tileCycles
}

// Find the smallest common work budget that saves enough slots. With N[i]
// eligible tiles per scene, stacking them in rows saves sum(N) - max(N)
// slots. This is monotone in both the row limit and the work budget.
func sceneBGSwapLimits(tiles []sceneBGTile, banks []sceneBackground, excess int) []int {
	exclusive := make([]int, len(banks))
	for _, t := range tiles[1:] {
		if !t.resident {
			exclusive[t.scene]++
		}
	}
	fits := func(counts []int, limit int) bool {
		sum, rows := 0, 0
		for _, n := range counts {
			count := min(n, limit)
			sum += count
			rows = max(rows, count)
		}
		return sum-rows >= excess
	}
	fewest := sort.Search(excess+1, func(rows int) bool { return fits(exclusive, rows) })
	if fewest > excess {
		return nil
	}

	// Layer counts cannot predict a late start to VBlank. Limit the
	// extra swap prefix to one 64x32 screen's worth of data beyond the
	// shortest feasible prefix, even across a large difference in weights.
	const screenTiles = 64 * 32 * 2 / 64
	maxRows := min(excess, fewest+screenTiles)
	weights := make([]int, len(banks))
	hi := 0
	for i, b := range banks {
		weights[i] = b.entryWeight()
		hi = max(hi, weights[i]+min(maxRows, exclusive[i]))
	}
	limits := make([]int, len(banks))
	setBudget := func(budget int) bool {
		for i, n := range exclusive {
			// Animation targets already need restoring on entry.
			limits[i] = min(n, maxRows, max(len(banks[i].pinned), budget-weights[i]))
		}
		return fits(limits, maxRows)
	}
	setBudget(sort.Search(hi+1, setBudget))
	return limits
}

// Each row contains one exclusive tile per participating scene, animation
// targets first. Collapse the fullest rows until the bank fits.
func assignSceneBGSwaps(tiles []sceneBGTile, banks []sceneBackground, excess int) int {
	limits := sceneBGSwapLimits(tiles, banks, excess)
	if limits == nil {
		return 0
	}
	counts := make([]int, len(banks))
	var rows [][]int
	for i := 1; i < len(tiles); i++ {
		tile := &tiles[i]
		tile.slot = 0
		if tile.resident {
			continue
		}
		rank := counts[tile.scene]
		if rank >= limits[tile.scene] {
			continue
		}
		if rank == len(rows) {
			rows = append(rows, nil)
		}
		rows[rank] = append(rows[rank], i)
		counts[tile.scene]++
	}
	swaps := 0
	for _, row := range rows {
		if len(row) < 2 {
			break
		}
		swaps++
		saved := min(len(row)-1, excess)
		for _, i := range row[:saved+1] {
			tiles[i].slot = swaps
		}
		excess -= saved
		if excess == 0 {
			break
		}
	}
	if excess != 0 {
		return 0
	}
	next := swaps + 1
	for i := 1; i < len(tiles); i++ {
		if tiles[i].slot == 0 {
			tiles[i].slot = next
			next++
		}
	}
	return swaps
}
