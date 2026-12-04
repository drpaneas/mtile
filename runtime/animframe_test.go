//go:build !mtile_mode0

package runtime

import "testing"

// The fixture clip "idle" holds poses 2,0,1 at 12 FPS; "attack" is the same
// table without looping, and "empty" has no frames.
func TestAnimationFrameSelectsExplicitIndexOnly(t *testing.T) {
	c := animationFixture(t)
	for _, test := range []struct {
		clip  string
		frame Value
		want  int
	}{
		{"idle", IntVal(0), 2}, {"idle", IntVal(1), 0}, {"idle", IntVal(2), 1},
		{"attack", IntVal(0), 2}, {"attack", IntVal(2), 1},
		// Looping never wraps an explicit index and holding never clamps it.
		{"idle", IntVal(3), -1}, {"attack", IntVal(3), -1}, {"idle", IntVal(32767), -1},
		{"idle", IntVal(-1), -1}, {"idle", NumVal(One / 2), -1}, {"idle", NumVal(One + One/2), -1},
		{"idle", NilVal(), -1}, {"idle", BoolVal(true), -1},
		{"empty", IntVal(0), -1}, {"missing", IntVal(0), -1},
	} {
		id := c.animationClipNamed([]byte(test.clip))
		if got := c.animationPoseFrameID(id, test.frame); got != test.want {
			t.Errorf("%s frame %v = %d, want %d", test.clip, test.frame, got, test.want)
		}
	}
	for _, id := range []int{-1, len(c.cart.AnimationClips)} {
		if got := c.animationPoseFrameID(id, IntVal(0)); got != -1 {
			t.Fatalf("invalid clip ID %d = %d", id, got)
		}
	}
}

// A frame index must not move with FPS, the update clock, or elapsed time.
func TestAnimationFrameIgnoresEveryClock(t *testing.T) {
	c := animationFixture(t)
	for _, rate := range []int{30, 60} {
		for _, tick := range []uint32{0, 7, 32768, 1 << 31, ^uint32(0)} {
			c.SetTickRate(rate)
			c.updateTick = tick
			for frame := range 3 {
				want := int(c.cart.AnimationFrames[frame])
				if got := c.animationPoseFrameID(0, IntVal(frame)); got != want {
					t.Fatalf("rate %d tick %d frame %d = %d, want %d", rate, tick, frame, got, want)
				}
			}
		}
	}
	c.cart.AnimationClips[0].FPS = 1
	if got := c.animationPoseFrameID(0, IntVal(2)); got != int(c.cart.AnimationFrames[2]) {
		t.Fatalf("FPS changed the explicit frame: %d", got)
	}
}

func TestAnimationFrameDrawMatchesTheClipPosePixels(t *testing.T) {
	for frame := range 4 {
		for _, flip := range [][2]bool{{false, false}, {true, false}, {false, true}, {true, true}} {
			got, want := animationFixture(t), animationFixture(t)
			got.Cls(4)
			want.Cls(4)
			name := got.InternStatic("idle")
			id := got.animationPoseFrameID(0, IntVal(frame))
			got.AnimFrameV(name, IntVal(40), IntVal(40), IntVal(frame), BoolVal(flip[0]), BoolVal(flip[1]))
			x, y := 40, 40
			if flip[0] {
				x += 16
			}
			if flip[1] {
				y += 8
			}
			want.drawPose(id, x, y, flip[0], flip[1])
			assertFramesMatch(t, got, want, "animframe uses the clip bounds for the selected pose")
		}
	}
}

// Every dispatch path (name, clip ID, static name; plain, site, site-from-
// base) must publish identical pixels for the same explicit frame.
func TestAnimationFrameDispatchPathsMatch(t *testing.T) {
	for frame := range 4 {
		for _, flip := range [][2]bool{{false, false}, {true, true}} {
			reference := animationFixture(t)
			reference.Cls(4)
			reference.AnimFrameV(reference.InternStatic("idle"), IntVal(40), IntVal(40), IntVal(frame), BoolVal(flip[0]), BoolVal(flip[1]))
			for name, draw := range map[string]func(*Context, Value){
				"id": func(c *Context, name Value) {
					c.AnimFrameIDV(0, IntVal(40), IntVal(40), IntVal(frame), BoolVal(flip[0]), BoolVal(flip[1]))
				},
				"id-site": func(c *Context, name Value) {
					c.AnimFrameIDSiteV(IntVal(0), IntVal(0), 0, IntVal(40), IntVal(40), IntVal(frame), BoolVal(flip[0]), BoolVal(flip[1]))
				},
				"id-base": func(c *Context, name Value) {
					c.AnimFrameIDSiteFromBaseV(IntVal(0), IntVal(0), IntVal(4), 0, IntVal(40), IntVal(40), IntVal(frame), BoolVal(flip[0]), BoolVal(flip[1]))
				},
				"name-site": func(c *Context, name Value) {
					c.AnimFrameSiteV(IntVal(0), IntVal(0), name, IntVal(40), IntVal(40), IntVal(frame), BoolVal(flip[0]), BoolVal(flip[1]))
				},
				"name-base": func(c *Context, name Value) {
					c.AnimFrameSiteFromBaseV(IntVal(0), IntVal(0), IntVal(4), name, IntVal(40), IntVal(40), IntVal(frame), BoolVal(flip[0]), BoolVal(flip[1]))
				},
				"static": func(c *Context, name Value) {
					c.AnimFrameStaticV(name, IntVal(40), IntVal(40), IntVal(frame), BoolVal(flip[0]), BoolVal(flip[1]))
				},
				"static-site": func(c *Context, name Value) {
					c.AnimFrameStaticSiteV(IntVal(0), IntVal(0), name, IntVal(40), IntVal(40), IntVal(frame), BoolVal(flip[0]), BoolVal(flip[1]))
				},
				"static-base": func(c *Context, name Value) {
					c.AnimFrameStaticSiteFromBaseV(IntVal(0), IntVal(0), IntVal(4), name, IntVal(40), IntVal(40), IntVal(frame), BoolVal(flip[0]), BoolVal(flip[1]))
				},
			} {
				t.Run(name, func(t *testing.T) {
					c := animationFixture(t)
					c.Cls(4)
					draw(c, c.InternStatic("idle"))
					assertFramesMatch(t, c, reference, "animframe dispatch path changed pixels")
				})
			}
		}
	}
}

// anim and animframe must agree whenever the clock selects the same frame.
func TestAnimationFrameAgreesWithTheClockSelectedPose(t *testing.T) {
	c := animationFixture(t)
	c.SetTickRate(60)
	for tick := range uint32(60) {
		c.updateTick = tick
		name := c.InternStatic("idle")
		clocked := c.animationPose(name, NilVal())
		frame := int(tick) * 12 / 60 % 3
		if explicit := c.animationPoseFrameID(0, IntVal(frame)); explicit != clocked {
			t.Fatalf("tick %d: animframe %d != anim %d", tick, explicit, clocked)
		}
	}
}

func TestAnimationFrameDrawsDoNotAllocate(t *testing.T) {
	c := animationFixture(t)
	name := c.InternStatic("idle")
	if allocs := testing.AllocsPerRun(100, func() {
		c.AnimFrameStaticV(name, IntVal(40), IntVal(40), IntVal(1), BoolVal(true), BoolVal(true))
	}); allocs != 0 {
		t.Fatalf("explicit frame drawing allocated %g times", allocs)
	}
}
