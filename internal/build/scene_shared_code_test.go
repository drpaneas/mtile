package build

import (
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/transpiler"
)

var sharedNames = []string{"half_step", "steer", "gravity"}

// The test scene deliberately includes a nested pure call and power-of-two
// division, which require both a renamed callee and a numeric runtime helper.
const sharedMotion = `
function half_step(value)
  return value / 2
end

function steer(value, cap)
  if value < 0 then return half_step(-value) end
  if value > cap then return cap + half_step(value - cap) end
  return value + half_step(cap - value)
end

function gravity(value)
  if value < 0 then return 1 end
  return value + 2
end
`

// transpileBank renders one scene bank the way a real build does: the shared
// Lua module followed by scene-specific code, so that the transpiler's numbered
// temporaries differ between banks even where the Lua is identical.
// edits is an old/new pair applied to the shared Lua, for banks that are meant
// to disagree with their neighbours.
func transpileBank(t *testing.T, sceneLua string, edits ...string) string {
	t.Helper()
	shared := sharedMotion
	for i := 0; i+1 < len(edits); i += 2 {
		if !strings.Contains(shared, edits[i]) {
			t.Fatalf("shared Lua no longer contains %q", edits[i])
		}
		shared = strings.Replace(shared, edits[i], edits[i+1], 1)
	}
	bank, err := transpiler.Transpile("scene.lua", shared+"\n"+sceneLua, transpiler.Options{})
	if err != nil {
		t.Fatalf("transpile scene: %v", err)
	}
	return bank
}

// steerScene calls every shared routine so the bank keeps all of them, with a
// per-scene expression so the two banks are not byte-identical files.
func steerScene(seed int) string {
	return `
function _update()
  local vx = ` + itoa(seed) + `
  vx = steer(vx, 12)
  local fall = gravity(vx)
  print(fall, 1, 1, 7)
end
function _draw() end
`
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	return string(rune('0' + n%10)) // single digit is plenty for these fixtures
}

func mustParse(t *testing.T, name, src string) *token.FileSet {
	t.Helper()
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, name, src, parser.ParseComments); err != nil {
		t.Fatalf("%s does not parse: %v", name, err)
	}
	return fset
}

func TestShareSceneCodeSharesMatchingNumericCode(t *testing.T) {
	banks := []string{transpileBank(t, steerScene(1)), transpileBank(t, steerScene(2))}
	updated, shared, err := shareSceneCode(banks, sharedNames)
	if err != nil {
		t.Fatalf("shareSceneCode: %v", err)
	}
	if shared == "" {
		t.Fatal("expected the matching steering code to be shared")
	}
	mustParse(t, "shared.go", shared)

	for _, name := range sharedNames {
		if !strings.Contains(shared, "//go:noinline\nfunc Shared_"+name+"(") {
			t.Errorf("shared package is missing //go:noinline func Shared_%s", name)
		}
	}
	// The steering core keeps calling the fraction helper, now receiverless and
	// without a context, and the numeric helper it needs travelled with it.
	if !strings.Contains(shared, "Shared_half_step(v") {
		t.Error("shared steering core does not call the shared fraction helper")
	}
	if !strings.Contains(shared, "func gluNumberDivPow2(") {
		t.Error("shared package is missing the gluNumberDivPow2 helper it calls")
	}
	for _, banned := range []string{"*rt.Context", "g *Game", "g.", "c,", "c)"} {
		if strings.Contains(shared, banned) {
			t.Errorf("shared package still mentions bank state or context: %q", banned)
		}
	}

	for i, bank := range updated {
		mustParse(t, "bank.go", bank)
		if bank == banks[i] {
			t.Fatalf("bank %d was not rewritten", i)
		}
		if !strings.Contains(bank, `sharedcode "`+SharedCodeImport+`"`) {
			t.Errorf("bank %d does not import the shared package", i)
		}
		for _, name := range sharedNames {
			want := "return sharedcode.Shared_" + name + "("
			if !strings.Contains(bank, want) {
				t.Errorf("bank %d does not forward %s", i, name)
			}
			if !strings.Contains(bank, "func (g *Game) "+name+"(c *rt.Context") {
				t.Errorf("bank %d no longer declares the original %s method", i, name)
			}
		}
		// Only the bodies and the import block moved: the rest of the bank,
		// including its own scene code, is untouched.
		if !strings.Contains(bank, "func (g *Game) Update(c *rt.Context)") {
			t.Errorf("bank %d lost its scene code", i)
		}
		if removed := len(banks[i]) - len(bank); removed <= 0 {
			t.Errorf("bank %d only shrank by %d bytes", i, removed)
		}
	}
	assertCompiles(t, shared)
}

// assertCompiles type-checks the shared package against the real runtime,
// which is what actually proves the moved code needs no Game and no context.
func assertCompiles(t *testing.T, shared string) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping toolchain check in short mode")
	}
	path := filepath.Join(t.TempDir(), "shared.go")
	if err := os.WriteFile(path, []byte(shared), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", path).CombinedOutput(); err != nil {
		t.Fatalf("shared package does not compile: %v\n%s", err, out)
	}
}

func TestShareSceneCodeRejectsDifferingAndStatefulCode(t *testing.T) {
	// Bank two computes a different gravity and both banks read scene state in
	// a routine that otherwise looks numeric.
	stateful := `
score = 0
function bonus(points)
  score = score + points
  return score
end
`
	first := transpileBank(t, stateful+steerScene(1))
	second := transpileBank(t, stateful+steerScene(2),
		"value < 0 then return 1 end", "value < 0 then return 2 end")
	names := append([]string{"bonus"}, sharedNames...)

	updated, shared, err := shareSceneCode([]string{first, second}, names)
	if err != nil {
		t.Fatalf("shareSceneCode: %v", err)
	}
	if strings.Contains(shared, "bonus") {
		t.Error("a routine that reads and writes scene state was shared")
	}
	if strings.Contains(shared, "gravity") {
		t.Error("a routine the two banks disagree on was shared")
	}
	if !strings.Contains(shared, "Shared_steer") {
		t.Error("the agreeing steering code should still be shared")
	}
	for i, bank := range updated {
		mustParse(t, "bank.go", bank)
		if !strings.Contains(bank, "func (g *Game) gravity(c *rt.Context") {
			t.Fatalf("bank %d lost its own gravity routine", i)
		}
		if strings.Contains(bank, "sharedcode.Shared_gravity") {
			t.Errorf("bank %d forwards a routine that was not shared", i)
		}
		if strings.Contains(bank, "sharedcode.Shared_bonus") {
			t.Errorf("bank %d forwards a stateful routine", i)
		}
	}
}

func TestShareSceneCodeLeavesBanksAloneWhenThereIsNothingToShare(t *testing.T) {
	bank := transpileBank(t, steerScene(1))
	for _, tc := range []struct {
		name  string
		banks []string
		names []string
	}{
		{"no names", []string{bank, bank}, nil},
		{"single bank", []string{bank}, sharedNames},
		{"unknown names", []string{bank, bank}, []string{"no_such_function"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			updated, shared, err := shareSceneCode(tc.banks, tc.names)
			if err != nil {
				t.Fatalf("shareSceneCode: %v", err)
			}
			if shared != "" {
				t.Error("expected no shared package")
			}
			for i := range tc.banks {
				if updated[i] != tc.banks[i] {
					t.Errorf("bank %d was rewritten", i)
				}
			}
		})
	}
}
