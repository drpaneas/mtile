//go:build mtile_mode0 && mtile_scene_banks && mtile_mode0_obj && mtile_mode0_text

package runtime

// PrintSceneCounter draws a compiler-proven integer in 0..999 using the
// scene's precomputed OBJ tiles and shapes for '0' through '9'.
func (c *Context) PrintSceneCounter(n int, digits *[10]uint16, x, y Value, color byte) int {
	var tiles [3]uint16
	count := sceneCounterTiles(&tiles, n, digits)
	return c.PrintSceneRun(tiles[:count], x, y, color)
}

func sceneCounterTiles(tiles *[3]uint16, n int, digits *[10]uint16) int {
	if n < 10 {
		tiles[0] = digits[n]
		return 1
	}
	// 205/2048 exceeds 1/10 by 1/10240. For n <= 999 the error is
	// below 0.1, so shifting gives floor(n/10) without ARM division.
	tens := n * 205 >> 11
	ones := n - tens*10
	if n < 100 {
		tiles[0], tiles[1] = digits[tens], digits[ones]
		return 2
	}
	hundreds := tens * 205 >> 11
	tiles[0], tiles[1], tiles[2] = digits[hundreds], digits[tens-hundreds*10], digits[ones]
	return 3
}
