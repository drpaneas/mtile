package transpiler

import (
	"fmt"
	"go/format"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestSceneBackgroundSharing(t *testing.T) {
	var group, live SceneBackgrounds
	sources := make([]string, 2)
	for i := range sources {
		opts := sceneBankOptions()
		opts.SheetW, opts.Sheet = 32, make([]byte, 32*8)
		// Slots 1 and 2 have identical pixels. The second bank
		// mirrors them, and animates slot 2 using slot 3. Slot 3
		// belongs to the sheet, but is never itself on the map.
		opts.Sheet[8+7*i], opts.Sheet[16+7*i], opts.Sheet[24] = 3, 3, 7
		opts.Map[1] = 2
		opts.SceneBackgrounds = &group
		lua := bankSceneLua
		if i == 1 {
			lua = strings.Replace(lua, "cls(0)", "cls(0) bgcopy(2,3)", 1)
		}
		var err error
		var report RendererReport
		sources[i], report, err = TranspileWithReport("bank.lua", lua, opts)
		if err != nil {
			t.Fatal(err)
		}
		opts.SceneBackgrounds = &live
		if actual, err := AnalyzeSceneBackground("bank.lua", lua, opts); err != nil ||
			actual.Mode0Layers != report.Mode0Layers || actual.SceneBGTileCount != report.SceneBGTileCount {
			t.Fatalf("analysis disagrees with build: %+v (%v)", actual, err)
		}
	}
	plans, restore, _ := group.pack(3, true)
	if !slices.Equal(restore, []int{0, 2}) || len(plans[0].words) != 3*16 ||
		len(plans[1].words) != 0 || !slices.Equal(plans[0].entries, []uint16{0, 2, 2, 0}) ||
		!slices.Equal(plans[1].entries, []uint16{0, 2 | 1024, 1, 0}) {
		t.Fatalf("invalid sharing or mutable prefix: %v %v", plans, restore)
	}
	if plans[0].words[17] != 3<<24 || plans[0].words[32] != 3 {
		t.Fatal("lost authored pixels in private or shared tile")
	}
	if _, restore, _ := group.pack(2, true); restore != nil {
		t.Fatal("oversized bank must use independent loads")
	}
	bounds, usage := group.LinkWithUsage(sources, 3)
	if !slices.Equal(bounds, restore) || !reflect.DeepEqual(usage, live.Usage(3)) || !usage.Shared || usage.Required != 3 {
		t.Fatalf("live analysis disagrees with build: %v %+v", bounds, usage)
	}
	if !slices.Equal(usage.Uploads, []int{0, 1}) {
		t.Fatalf("wrong resident and animation uploads: %v", usage.Uploads)
	}
	for _, source := range sources {
		if _, err := format.Source([]byte(source)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSceneBackgroundSharingFallsBack(t *testing.T) {
	for _, tc := range []struct {
		name, lua string
		pixel     byte
		scene     int
		reason    string
	}{
		{"mset", bankSceneLua + "\nfunction _update() mset(1,1,1) end", 3, 1, "uses mset()"},
		{"no overlap", bankSceneLua, 5, -1, "no shared artwork"},
		{"no BG", "function _draw() cls(0) end", 3, 1, "has no background"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var group SceneBackgrounds
			opts := sceneBankOptions()
			opts.SceneBackgrounds = &group
			first, _, err := TranspileWithReport("bank.lua", bankSceneLua, opts)
			if err != nil {
				t.Fatal(err)
			}
			opts.Sheet[8] = tc.pixel
			second, _, err := TranspileWithReport("bank.lua", tc.lua, opts)
			if err != nil {
				t.Fatal(err)
			}
			sources := []string{first, second}
			restore, usage := group.LinkWithUsage(sources, 32)
			if restore != nil || !reflect.DeepEqual(usage, group.Usage(32)) || usage.Shared || usage.Scene != tc.scene || usage.Reason != tc.reason {
				t.Fatalf("incorrect fallback: %+v", usage)
			}
			secondTiles := 2
			if tc.name == "no BG" {
				secondTiles = 0
			}
			if !slices.Equal(usage.Uploads, []int{2, secondTiles}) {
				t.Fatalf("wrong independent upload: %v", usage.Uploads)
			}
			if !strings.Contains(sources[0], "var sceneBackgroundROM = [32]uint32") ||
				!strings.Contains(sources[0], "var sceneBGEntriesROM = [0]uint16") {
				t.Fatal("independent bank was not preserved")
			}
		})
	}
}

func TestSceneBackgroundUsageBoundaries(t *testing.T) {
	capacity := SceneBGCapacity(4)
	if capacity != 768 {
		t.Fatal(capacity)
	}
	for _, required := range []int{767, 768, 769, 1050} {
		t.Run(fmt.Sprint(required), func(t *testing.T) {
			// Each individual bank fits. The group shares one nonblank
			// tile, plus both use the same transparent slot zero.
			tile := func(id int) [64]byte { return [64]byte{1, byte(id), byte(id >> 8)} }
			var group SceneBackgrounds
			group.banks = []sceneBackground{
				{tiles: [][64]byte{{}, tile(1)}},
				{tiles: [][64]byte{{}, tile(1)}},
			}
			for id := 2; id < required; id++ {
				bank := &group.banks[id%2]
				bank.tiles = append(bank.tiles, tile(id))
			}
			// A duplicate beyond the 10-bit index range still counts once.
			group.banks[1].tiles = append(group.banks[1].tiles, tile(required-1))
			usage := group.Usage(capacity)
			plans, restore, linked := group.pack(capacity, true)
			if !reflect.DeepEqual(usage, linked) || !usage.Shared || usage.Required != required || usage.Capacity != capacity ||
				usage.Swaps != max(0, required-capacity) || usage.Used != min(required, capacity) ||
				usage.Reason != "" || usage.Scene != -1 {
				t.Fatalf("incorrect shared budget: %+v", usage)
			}
			checkSceneBGEntries(t, group, plans, restore, usage)
		})
	}
	if usage := (&SceneBackgrounds{}).Usage(capacity); usage.Shared || usage.Reason != "needs multiple scenes" || usage.Required != 0 {
		t.Fatal(usage)
	}
}

func TestSceneBackgroundSwapMutableAndMirroredTiles(t *testing.T) {
	// Irrespective of authored IDs, prefer a slot that already needs to
	// be restored on entry. Scene 0 sees its exclusive tile twice, once
	// flipped. Scene 2 can write its own IDs 2 and 3 independently.
	group := SceneBackgrounds{banks: []sceneBackground{
		{tiles: [][64]byte{{}, {1}, {2}, {63: 2}}},
		{tiles: [][64]byte{{}, {7: 1}, {3}}},
		{tiles: [][64]byte{{}, {56: 1}, {4}, {4}}, pinned: map[int]struct{}{2: {}, 3: {}}},
	}}
	for _, capacity := range []int{5, 4} {
		plans, restore, usage := group.pack(capacity, true)
		if !reflect.DeepEqual(usage, group.Usage(capacity)) || !usage.Shared || usage.Required != 6 || usage.Used != capacity || usage.Swaps != 1 {
			t.Fatalf("incorrect swap decision: %+v", usage)
		}
		if plans[0].entries[2] != 1 || plans[0].entries[3] != 1|3072 || plans[2].entries[2] != 1 ||
			plans[2].entries[3] != 2 || restore[0] != 2 || restore[2] != 3 {
			t.Fatalf("incorrect placement: %v, %v, restore %v", plans[0].entries, plans[2].entries, restore)
		}
		if capacity == 5 && (restore[1] != 0 || len(plans[1].words) != 0) {
			t.Fatal("a scene without swapped or mutable tiles must need no upload")
		}
		if capacity == 4 && (plans[1].entries[2] != 1 || restore[1] != 2) {
			t.Fatal("one shared slot should carry all three exclusive tiles")
		}
		checkSceneBGEntries(t, group, plans, restore, usage)
	}
}

func TestSceneBackgroundBalancesEntryUploads(t *testing.T) {
	// All 1,024 tiles must fit in 768 slots. The four-layer scene
	// already has more map and animation work on entry.
	group := SceneBackgrounds{banks: []sceneBackground{
		{layers: 3}, {layers: 3}, {layers: 4, pinned: map[int]struct{}{2: {}, 3: {}, 4: {}, 5: {}}},
	}}
	for i := range group.banks {
		group.banks[i].tiles = [][64]byte{{}, {1}}
	}
	for id := 2; id < 1024; id++ {
		bank := &group.banks[id%3]
		bank.tiles = append(bank.tiles, [64]byte{2, byte(id), byte(id >> 8)})
	}
	for range 3 {
		plans, restore, usage := group.pack(768, true)
		if !usage.Shared || usage.Required != 1024 || usage.Used != 768 || !reflect.DeepEqual(usage, group.Usage(768)) {
			t.Fatalf("live planner disagrees with build: %+v", usage)
		}
		for i, b := range group.banks {
			if (b.layers == 4 && usage.Uploads[i] >= 120) || (b.layers == 3 && usage.Uploads[i] <= 128) {
				t.Fatalf("unbalanced uploads: %+v", usage)
			}
		}
		checkSceneBGEntries(t, group, plans, restore, usage)
		// Rotate the boot scene. No name or manifest order should decide
		// which scene gets the smaller transfer.
		a := group.banks
		a[0], a[1], a[2] = a[1], a[2], a[0]
	}
	// Scarce alternatives must constrain balancing, never force a
	// feasible layout to fall back to separate banks.
	a := group.banks
	a[1].tiles = append(a[1].tiles, a[0].tiles[4:]...)
	a[0].tiles = a[0].tiles[:4]
	plans, restore, usage := group.pack(768, true)
	if !usage.Shared || !slices.Equal(usage.Uploads, []int{2, 254, 254}) {
		t.Fatalf("wrong constrained plan: %+v", usage)
	}
	checkSceneBGEntries(t, group, plans, restore, usage)
}

func TestSceneBackgroundBoundsExtraSwapsAcrossUnequalLayers(t *testing.T) {
	// A 1,536-tile group needs at least 256 four-way swap slots.
	// Unrestricted layer weights grew the first level's upload to 350
	// tiles and caused a black frame on entry.
	group := SceneBackgrounds{banks: []sceneBackground{
		{layers: 1}, {layers: 1}, {layers: 4}, {layers: 1},
	}}
	for i := range group.banks {
		group.banks[i].tiles = [][64]byte{{}, {1}}
	}
	for id := 2; id < 1536; id++ {
		b := &group.banks[id%4]
		b.tiles = append(b.tiles, [64]byte{2, byte(id), byte(id >> 8)})
	}
	plans, restore, usage := group.pack(768, true)
	if !usage.Shared || usage.Required != 1536 || usage.Used != 768 || usage.Swaps != 320 ||
		!slices.Equal(usage.Uploads, []int{320, 320, 128, 320}) || !reflect.DeepEqual(usage, group.Usage(768)) {
		t.Fatalf("unexpected bounded layout: %+v", usage)
	}
	checkSceneBGEntries(t, group, plans, restore, usage)
}

func TestSceneBackgroundSwapFallback(t *testing.T) {
	// Each scene fits on its own. The pairwise-shared artwork occupies
	// all four slots, leaving no room for the scene-exclusive tiles.
	group := SceneBackgrounds{banks: []sceneBackground{
		{tiles: [][64]byte{{}, {1}, {2}, {4}}},
		{tiles: [][64]byte{{}, {2}, {3}, {5}}},
		{tiles: [][64]byte{{}, {3}, {1}, {6}}},
	}}
	plans, restore, usage := group.pack(4, true)
	if plans != nil || restore != nil || !reflect.DeepEqual(usage, group.Usage(4)) || usage.Shared || usage.Swaps != 0 || usage.Used != 0 ||
		usage.Required != 7 || usage.Reason != "insufficient scene-exclusive tiles" {
		t.Fatalf("unsafe plan: %+v", usage)
	}
	plans, restore, usage = group.pack(5, true)
	if !usage.Shared || usage.Used != 5 || usage.Swaps != 1 {
		t.Fatalf("one extra slot should permit three-way sharing: %+v", usage)
	}
	checkSceneBGEntries(t, group, plans, restore, usage)
}

// Reproduce boot and every directed scene transition. After comparing the
// displayed pixels, dirty each animation target to exercise its next reset.
func checkSceneBGEntries(t *testing.T, g SceneBackgrounds, plans []mode0BackgroundPlan, restore []int, usage SceneBGUsage) {
	t.Helper()
	vram := slices.Clone(plans[0].words)
	if len(vram) != usage.Used*16 {
		t.Fatalf("boot bank size %d, budget %+v", len(vram), usage)
	}
	for i, prefix := range restore {
		if usage.Uploads[i] != max(0, prefix-1) {
			t.Fatalf("scene %d transfer disagrees with restore bound: %v %v", i, usage.Uploads, restore)
		}
	}
	check := func(scene int) {
		bank := g.banks[scene]
		for id, pixels := range bank.tiles {
			entry := plans[scene].entries[id]
			base := int(entry&1023) * 16
			flip := int(entry>>10&1)*7 + int(entry>>11&1)*56
			for offset, want := range pixels {
				at := offset ^ flip
				if got := byte(vram[base+at/4] >> (8 * (at % 4))); got != want {
					t.Fatalf("scene %d ID %d offset %d: got %d, want %d", scene, id, offset, got, want)
				}
			}
		}
		for id := range bank.pinned {
			vram[int(plans[scene].entries[id])*16] = 0xDEADBEEF
		}
	}
	check(0)
	for from := range plans {
		for to := range plans {
			for _, scene := range []int{from, to} {
				prefix := plans[scene].words
				if usage.Swaps == 0 {
					prefix = plans[0].words
				} else if scene > 0 && len(prefix) != restore[scene]*16 {
					t.Fatalf("scene %d stores more than its prefix", scene)
				}
				copy(vram, prefix[:restore[scene]*16])
				check(scene)
			}
		}
	}
}

func TestSceneBackgroundInvalidEditDoesNotCollectBank(t *testing.T) {
	var group SceneBackgrounds
	opts := sceneBankOptions()
	opts.SceneBackgrounds = &group
	for _, lua := range []string{"function _draw(", "function _draw() cls(0) map() bgcopy(2,1) end",
		`function _draw() cls(0) map() bganim("absent",1) end`, "function _draw() map(5) end"} {
		if _, err := AnalyzeSceneBackground("bank.lua", lua, opts); err == nil || len(group.banks) != 0 {
			t.Fatalf("accepted %s: %v", lua, err)
		}
	}
}
