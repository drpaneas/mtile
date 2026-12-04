package build

import (
	"fmt"
	"slices"
	"strings"

	"github.com/drpaneas/mtile/internal/assetsync"
	"github.com/drpaneas/mtile/internal/sourcebundle"
)

// ResolveProjectSources resolves project Lua and on-demand map object data.
func ResolveProjectSources(projectDir, entry string, overlay map[string]string) (sourcebundle.Bundle, error) {
	return resolveRoomSources(projectDir, entry, overlay, 0)
}

func resolveRoomSources(projectDir, entry string, overlay map[string]string, preview int) (sourcebundle.Bundle, error) {
	loaded := false
	bundle, err := sourcebundle.ResolveWithGeneratedModule(projectDir, entry, overlay, "mtile_map_objects", func() (string, error) {
		loaded = true
		data, err := assetsync.LoadMapObjects(projectDir)
		if err != nil {
			return "", err
		}
		if preview != 0 && (data.Rooms == nil || !slices.Contains(data.Rooms.Playable, preview)) {
			return "", fmt.Errorf("room %d is not playable", preview)
		}
		source := mapObjectsLua(data)
		if data.Rooms != nil {
			roomSource, err := mapRoomSource(data, preview)
			if err != nil {
				return "", err
			}
			source += roomSource
		}
		return source, nil
	})
	if err == nil && preview != 0 && !loaded {
		err = fmt.Errorf("play room requires the mtile_map_objects module")
	}
	return bundle, err
}

func mapObjectsLua(data assetsync.MapObjectsFile) string {
	var source strings.Builder
	fmt.Fprintf(&source, "mtile_map_object_count = %d\n", len(data.Objects))
	kindIDs := make(map[string]int, len(data.ObjectKinds))
	for i, kind := range data.ObjectKinds {
		kindIDs[kind] = i + 1
		fmt.Fprintf(&source, "mtile_map_object_kind_%s = %d\n", kind, i+1)
	}
	source.WriteString("function mtile_map_object_at(index)\n")
	if len(data.Objects) == 0 {
		source.WriteString("return 0,0,0,0,0\n")
	} else {
		fmt.Fprintf(&source, "if index < 1 or index > %d or index ~= flr(index) then return 0,0,0,0,0 end\n", len(data.Objects))
		writeMapObjectLookup(&source, data.Objects, kindIDs, 0)
	}
	source.WriteString("end\n")
	return source.String()
}

// A balanced tree keeps lookup logarithmic without constructing a Lua table.
func writeMapObjectLookup(source *strings.Builder, objects []assetsync.MapObject, ids map[string]int, start int) {
	if len(objects) == 1 {
		object := objects[0]
		fmt.Fprintf(source, "return %d,%d,%d,%d,%d\n", ids[object.Kind], object.X, object.Y, object.Facing, object.Warmup)
		return
	}
	middle := len(objects) / 2
	fmt.Fprintf(source, "if index <= %d then\n", start+middle)
	writeMapObjectLookup(source, objects[:middle], ids, start)
	source.WriteString("else\n")
	writeMapObjectLookup(source, objects[middle:], ids, start+middle)
	source.WriteString("end\n")
}
