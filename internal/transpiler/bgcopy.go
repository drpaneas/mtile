package transpiler

import "github.com/drpaneas/mtile/internal/luaparser"

const maxMode0BGCopyTargets = 16

func validateMode0BGCopyCall(call *luaparser.CallExpr, sheetTiles int, targets map[int]struct{}) error {
	if len(call.Args) != 2 {
		return mode0CallError(call, "M0_BGCOPY_ARGUMENTS", "expected bgcopy(destination, source) with two literal tile IDs")
	}
	dst, dstOK := staticNumberLiteral(call.Args[0])
	src, srcOK := staticNumberLiteral(call.Args[1])
	if !dstOK || !srcOK || dst < 1 || dst >= float64(sheetTiles) || src < 0 || src >= float64(sheetTiles) ||
		dst != float64(int(dst)) || src != float64(int(src)) {
		return mode0CallError(call, "M0_BGCOPY_ARGUMENTS", "bgcopy() requires literal sheet tile IDs and a nonzero destination")
	}
	targets[int(dst)] = struct{}{}
	if len(targets) > maxMode0BGCopyTargets {
		return mode0CallError(call, "M0_BGCOPY_BUDGET", "bgcopy() uses more than 16 distinct destination tiles")
	}
	return nil
}
