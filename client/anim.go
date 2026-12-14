package client

import (
	"fmt"
	"image/color"
	"math"
	"os"
	"sort"
	"strings"

	"cardgame/engine"
	"cardgame/protocol"
)

// ---- Animations -------------------------------------------------------------
//
// Every update from the server is one action plus everything it caused,
// as a list of events ("WeaponFired, ShieldHit, HullHit, ShipDestroyed").
// Instead of jumping straight to the new view, the client turns those
// events into a short timeline and plays it:
//
//	0.00s  the shot leaves the firing ship
//	0.30s  impact: shield ring, sparks, damage numbers rise
//	0.45s  the board switches to the new view; a destroyed ship explodes
//
// The board keeps showing the old view until the moment the server's
// result "lands" (the switch), so hull bars drop and ships vanish in step
// with the effects. Effects are little objects with a start time and a
// length, drawn each frame onto a transparent "effects layer" that the
// shader adds on top of the table (so they tilt with it), or straight onto
// the screen for things outside the table (banners, the fleet boxes).
//
// Time is counted in game ticks (60 a second), not the wall clock, so
// animations play the same on a slow machine and in tests.

const tps = 60.0

var debugFX = os.Getenv("HOLO_DEBUG") != ""

// fxKind is what an effect looks like.
type fxKind int

const (
	fxBeam        fxKind = iota // laser: a line that flashes and fades
	fxTracer                    // cannon: a few bolts flying from A to B
	fxMissile                   // missile/torpedo: a dot with a trail, curving
	fxMuzzle                    // a small flash where a shot starts
	fxShieldHit                 // a ring around the target
	fxHullHit                   // red flash over the target and sparks
	fxArmorHit                  // grey sparks
	fxNumber                    // a number rising and fading
	fxExplosion                 // a ship blowing up
	fxMaterialise               // a ship being deployed: scan line and outline
	fxLockOn                    // brackets closing on a chosen target
	fxMoveArrow                 // an arrow toward the row a ship is moving to
	fxPulse                     // a soft outline pulse (shields restored)
	fxBanner                    // screen: the "YOUR TURN" band
	fxBoxHit                    // screen: a fleet box flashing when the flagship is hit
	fxOrder                     // screen: the name of an order card being played
)

type effect struct {
	kind   fxKind
	t0     float64    // start, in seconds of game time
	dur    float64    // length, in seconds
	a, b   [2]float64 // points (table coordinates, or screen for screen effects)
	r      Rect       // the area it covers (a ship slot, a fleet box)
	col    color.RGBA
	text   string
	seed   float64 // varies sparks and debris between effects
	screen bool    // drawn on the screen instead of the table
	mine   bool    // fxBoxHit: my fleet box rather than the enemy's
}

// progress is how far through an effect we are, 0..1 (negative = not started).
func (e *effect) progress(now float64) float64 { return (now - e.t0) / e.dur }

// ghost is a ship the server has already removed, kept on the table
// until its explosion goes off.
type ghost struct {
	card  engine.CardInstance
	r     Rect
	until float64 // absolute time
}

// timeline plays one update.
type timeline struct {
	msg      protocol.ServerMsg
	start    float64
	switchAt float64 // when the new view replaces the old one (relative)
	end      float64 // relative
	steps    []step
	next     int
	switched bool
	ghosts   []ghost // until times relative; become real at the switch
}

type step struct {
	at float64
	fn func(now float64) // spawns effects; now is the absolute game time
}

// Anim holds everything that's moving on screen.
type Anim struct {
	now     float64
	effects []effect
	tl      *timeline
	queue   []protocol.ServerMsg

	pos     map[engine.InstanceID]Rect    // where each ship is drawn now
	ghosts  []ghost                       // destroyed ships still on screen until they blow up
	appear  map[engine.InstanceID]float64 // when a ship started materialising
	handIn  map[engine.InstanceID]float64 // when a hand card arrived
	posMe   engine.PlayerID               // whose side pos was laid out for
	shake   float64                       // screen shake strength, decays
	glitch  float64                       // hologram glitch strength, decays
	seedCtr float64
}

func newAnim() *Anim {
	return &Anim{
		pos:    map[engine.InstanceID]Rect{},
		appear: map[engine.InstanceID]float64{},
		handIn: map[engine.InstanceID]float64{},
		posMe:  -1,
	}
}

// Busy reports whether an update is still waiting to land on the board
// (clicks are ignored until then, so nothing is aimed at a ship that's
// about to be gone).
func (an *Anim) Busy() bool {
	return len(an.queue) > 0 || (an.tl != nil && !an.tl.switched)
}

// Active reports whether anything is still animating (the table then has
// to be redrawn every frame).
func (an *Anim) Active() bool {
	return an.tl != nil || len(an.effects) > 0 || an.shake > 0.01 || an.glitch > 0.01
}

func (an *Anim) add(e effect) {
	if debugFX {
		fmt.Fprintf(os.Stderr, "fx t=%.2f kind=%d a=%v b=%v r=%v %q\n", an.now, e.kind, e.a, e.b, e.r, e.text)
	}
	an.seedCtr++
	e.seed = an.seedCtr
	an.effects = append(an.effects, e)
}

// ---- Stepping ---------------------------------------------------------------

// tick advances time by one frame. apply is called with each update when
// its timeline reaches the switch.
func (an *Anim) tick(m *Model, apply func(protocol.ServerMsg)) {
	speed := 1.0
	if len(an.queue) > 1 {
		speed = 2.5 // falling behind (several updates waiting): hurry up
	}
	an.now += speed / tps

	if an.tl == nil && len(an.queue) > 0 {
		msg := an.queue[0]
		an.queue = an.queue[1:]
		an.tl = an.build(m, msg)
	}
	if tl := an.tl; tl != nil {
		rel := an.now - tl.start
		for tl.next < len(tl.steps) && tl.steps[tl.next].at <= rel {
			tl.steps[tl.next].fn(an.now)
			tl.next++
		}
		if !tl.switched && rel >= tl.switchAt {
			tl.switched = true
			apply(tl.msg)
			for _, g := range tl.ghosts {
				g.until += tl.start
				an.ghosts = append(an.ghosts, g)
			}
		}
		if tl.switched && tl.next >= len(tl.steps) && rel >= tl.end {
			an.tl = nil
		}
	}

	// Drop finished effects.
	live := an.effects[:0]
	for _, e := range an.effects {
		if e.progress(an.now) < 1 {
			live = append(live, e)
		}
	}
	an.effects = live

	live2 := an.ghosts[:0]
	for _, g := range an.ghosts {
		if an.now < g.until+0.35 {
			live2 = append(live2, g)
		}
	}
	an.ghosts = live2

	an.shake *= 0.88
	an.glitch *= 0.9
	if m.G != nil {
		an.glide(m)
	}
}

// glide moves every ship's drawn position a little toward its slot, so
// ships slide into place when rows change instead of jumping.
func (an *Anim) glide(m *Model) {
	target := m.shipRects()
	if an.posMe != m.Me { // first view, or the hotseat swapped sides: no sliding
		an.pos = map[engine.InstanceID]Rect{}
		an.posMe = m.Me
	}
	// While a destroyed ship is still waiting to blow up (and a moment
	// after), the others hold still, so nothing slides into a slot that
	// is still occupied by the wreck.
	hold := false
	for _, g := range an.ghosts {
		if an.now < g.until+0.35 {
			hold = true
		}
	}
	for id, t := range target {
		p, ok := an.pos[id]
		if !ok {
			an.pos[id] = t
			continue
		}
		if hold {
			continue
		}
		const rate = 0.16
		p.X += (t.X - p.X) * rate
		p.Y += (t.Y - p.Y) * rate
		if math.Abs(t.X-p.X) < 0.3 && math.Abs(t.Y-p.Y) < 0.3 {
			p = t
		}
		an.pos[id] = p
	}
	for id := range an.pos {
		if _, ok := target[id]; !ok {
			delete(an.pos, id)
		}
	}
	// New cards in the hand slide in.
	inHand := map[engine.InstanceID]bool{}
	for _, id := range m.G.Players[m.Me].Hand {
		inHand[id] = true
		if _, ok := an.handIn[id]; !ok {
			an.handIn[id] = an.now
		}
	}
	for id := range an.handIn {
		if !inHand[id] {
			delete(an.handIn, id)
		}
	}
	for id, t0 := range an.appear {
		if an.now-t0 > 1 {
			delete(an.appear, id)
		}
	}
}

// handProgress is how far a hand card has slid in, 0..1.
func (an *Anim) handProgress(id engine.InstanceID) float64 {
	t0, ok := an.handIn[id]
	if !ok {
		return 1
	}
	return clamp01((an.now - t0) / 0.45)
}

// gliding reports whether any ship is still sliding.
func (an *Anim) gliding(m *Model) bool {
	for id, t := range m.shipRects() {
		if an.pos[id] != t {
			return true
		}
	}
	return len(an.appear) > 0 || len(an.ghosts) > 0
}

// look is the shipLook for drawing the table.
func (an *Anim) look(m *Model) shipLook {
	rects := m.shipRects()
	return func(id engine.InstanceID) (Rect, float64) {
		r, ok := an.pos[id]
		if !ok {
			r = rects[id]
		}
		alpha := 0.0 // solid
		if t0, ok := an.appear[id]; ok {
			alpha = clamp01((an.now - t0) / 0.55)
			if alpha >= 1 {
				alpha = 0
			} else {
				alpha = math.Max(alpha, 0.02)
			}
		}
		return r, alpha
	}
}

func clamp01(x float64) float64 { return math.Max(0, math.Min(1, x)) }

// ---- Building a timeline from events --------------------------------------

// build turns one server update into a timeline.
func (an *Anim) build(m *Model, msg protocol.ServerMsg) *timeline {
	tl := &timeline{msg: msg, start: an.now}
	if msg.View == nil || m.G == nil {
		return tl // first view: nothing to animate from
	}
	newG, err := msg.View.Game(m.Defs)
	if err != nil {
		return tl
	}
	if msg.View.You != m.Me {
		// Practice mode switched sides: the old positions mean nothing
		// from the new side, so skip straight to the new view (with the
		// turn banner, from the new side's point of view).
		an.pos = map[engine.InstanceID]Rect{}
		for _, ev := range msg.Events {
			if ev.Type == engine.EvTurnStarted {
				text, col := "ENEMY TURN", colAmber
				if ev.Player == msg.View.You {
					text, col = "YOUR TURN", colCyan
				}
				tl.steps = append(tl.steps, step{0, func(now float64) {
					an.add(effect{kind: fxBanner, t0: now, dur: 1.5, screen: true, text: text, col: col})
				}})
			}
		}
		return tl
	}
	// Where things are: the old board for ships that were there already,
	// the new board for ships that have just arrived.
	newM := &Model{Defs: m.Defs, Me: m.Me, G: newG}
	newRects := newM.shipRects()
	oldRects := map[engine.InstanceID]Rect{}
	for id, r := range an.pos {
		oldRects[id] = r
	}
	rectOf := func(id engine.InstanceID) (Rect, bool) {
		if r, ok := oldRects[id]; ok {
			return r, true
		}
		r, ok := newRects[id]
		return r, ok
	}
	card := func(id engine.InstanceID) *engine.CardInstance {
		if c := newG.Cards[id]; c != nil {
			return c
		}
		return m.G.Cards[id]
	}
	// A point to aim at: a ship's centre, or the edge of the table on a
	// fleet's side for the flagship.
	aim := func(t engine.Target) ([2]float64, bool) {
		switch t.Kind {
		case engine.TargetShip:
			if r, ok := rectOf(t.Card); ok {
				return [2]float64{r.CX(), r.Y + 34}, true
			}
		case engine.TargetPlayer:
			x := 6.0
			if t.Player == m.Me {
				x = TableW - 6
			}
			return [2]float64{x, TableH / 2}, true
		}
		return [2]float64{}, false
	}
	sideCol := func(owner engine.PlayerID) color.RGBA { return sideInk(owner == m.Me) }

	cursor := 0.0  // where the next thing goes on the timeline
	impact := -1.0 // first impact (when the board switches, if nothing explodes)
	lastBlow := -1.0
	var interceptAt [2]float64            // where the last intercepted missile was shot down
	shotTo := map[engine.Target]float64{} // a shot already on its way to this target lands at...
	hitsOn := map[engine.Target]int{}     // numbers already shown on a target, to stack them
	effectSrc := engine.InstanceID(-1)    // source of the last card-effect volley
	volleyAt := 0.0

	at := func(t float64, fn func(now float64)) { tl.steps = append(tl.steps, step{t, fn}) }

	number := func(t float64, tg engine.Target, text string, col color.RGBA) {
		p, ok := aim(tg)
		if !ok {
			return
		}
		n := hitsOn[tg]
		hitsOn[tg]++
		at(t+0.08*float64(n), func(now float64) {
			an.add(effect{kind: fxNumber, t0: now, dur: 1.2, a: [2]float64{p[0] + float64(n%2*2-1)*float64(n)*12, p[1] - 6 - float64(n)*14}, col: col, text: text})
		})
	}
	// landing makes sure a hit has something that delivers it: a weapon
	// shot already flying there, or else a torpedo-like streak from the
	// card that caused it (an order, a Fireship going off...).
	landing := func(ev engine.Event) float64 {
		if t, ok := shotTo[ev.Target]; ok {
			return t
		}
		if ev.Card != effectSrc {
			effectSrc, volleyAt = ev.Card, cursor
			cursor += 0.4
		}
		to, ok := aim(ev.Target)
		if !ok {
			return volleyAt + 0.4
		}
		var from [2]float64
		owner := m.Me.Opponent()
		if c := card(ev.Card); c != nil {
			owner = c.Owner
		}
		if r, ok := rectOf(ev.Card); ok {
			from = [2]float64{r.CX(), r.Y + 34}
		} else { // an order card: launched from the fleet's own edge
			from = [2]float64{TableW - 20, to[1]}
			if owner != m.Me {
				from[0] = 20
			}
		}
		col := sideCol(owner)
		at(volleyAt, func(now float64) {
			an.add(effect{kind: fxMissile, t0: now, dur: 0.4, a: from, b: to, col: col})
		})
		shotTo[ev.Target] = volleyAt + 0.4
		return volleyAt + 0.4
	}
	firstImpact := func(t float64) {
		if impact < 0 || t < impact {
			impact = t
		}
	}

	for i, ev := range msg.Events {
		ev := ev
		switch ev.Type {
		case engine.EvWeaponFired:
			s := card(ev.Card)
			from, ok1 := aim(engine.ShipTarget(ev.Card))
			to, ok2 := aim(ev.Target)
			if s == nil || !ok1 || !ok2 || ev.Weapon >= len(s.Def.Weapons) {
				continue
			}
			w := s.Def.Weapons[ev.Weapon]
			kind, travel := weaponLook(w.Name)
			col := sideCol(s.Owner)
			start := cursor
			// Shot down on the way: the missile only gets ~70% of the way.
			if i+1 < len(msg.Events) && msg.Events[i+1].Type == engine.EvIntercepted {
				to = [2]float64{from[0] + (to[0]-from[0])*0.7, from[1] + (to[1]-from[1])*0.7}
				travel *= 0.7
				interceptAt = to
			}
			at(start, func(now float64) {
				an.add(effect{kind: fxMuzzle, t0: now, dur: 0.25, a: from, col: col})
				an.add(effect{kind: kind, t0: now, dur: travel + 0.15, a: from, b: to, col: col})
			})
			shotTo[ev.Target] = start + travel
			cursor = start + travel
			effectSrc = -1

		case engine.EvIntercepted:
			// A point-defense burst from the interceptor meets the missile.
			t := cursor
			firstImpact(t)
			p := interceptAt
			from, ok := aim(engine.ShipTarget(ev.Card))
			col := sideCol(ev.Player)
			at(t-0.12, func(now float64) {
				if ok {
					an.add(effect{kind: fxTracer, t0: now, dur: 0.2, a: from, b: p, col: col})
				}
			})
			at(t, func(now float64) {
				an.add(effect{kind: fxArmorHit, t0: now, dur: 0.5, a: p, col: rgb(0xFFF1C9)})
				an.add(effect{kind: fxShieldHit, t0: now, dur: 0.4, a: p, col: col})
			})
			at(t, func(now float64) {
				an.add(effect{kind: fxNumber, t0: now, dur: 1.1, a: p, text: "INTERCEPTED", col: col})
			})

		case engine.EvShieldHit:
			t := landing(ev)
			firstImpact(t)
			if p, ok := aim(ev.Target); ok {
				at(t, func(now float64) {
					an.add(effect{kind: fxShieldHit, t0: now, dur: 0.5, a: p, col: rgb(0xB8F3FF)})
				})
			}
			number(t, ev.Target, fmt.Sprintf("-%d SH", ev.Amount), rgb(0xB8F3FF))

		case engine.EvArmorBlocked:
			t := landing(ev)
			firstImpact(t)
			if p, ok := aim(ev.Target); ok {
				at(t, func(now float64) {
					an.add(effect{kind: fxArmorHit, t0: now, dur: 0.4, a: p, col: rgb(0xCFD8DC)})
				})
			}
			number(t, ev.Target, fmt.Sprintf("ARMOR %d", ev.Amount), rgb(0xA9B4BA))

		case engine.EvHullHit:
			t := landing(ev)
			firstImpact(t)
			if r, ok := rectOf(ev.Target.Card); ok {
				p, _ := aim(ev.Target)
				big := ev.Amount >= 4
				at(t, func(now float64) {
					an.add(effect{kind: fxHullHit, t0: now, dur: 0.45, a: p, r: r, col: colRed})
					an.shake = math.Max(an.shake, 2+float64(ev.Amount))
					if big {
						an.glitch = math.Max(an.glitch, 0.5)
					}
				})
			}
			number(t, ev.Target, fmt.Sprintf("-%d", ev.Amount), colRed)

		case engine.EvPlayerHit:
			t := landing(ev)
			firstImpact(t)
			mine := ev.Target.Player == m.Me
			at(t, func(now float64) {
				an.add(effect{kind: fxBoxHit, t0: now, dur: 0.8, screen: true, col: colRed, text: fmt.Sprintf("-%d", ev.Amount), mine: mine})
				an.shake = math.Max(an.shake, 6+float64(ev.Amount))
				an.glitch = math.Max(an.glitch, 0.8)
			})

		case engine.EvShipDestroyed:
			r, ok := rectOf(ev.Card)
			if !ok {
				continue
			}
			t := math.Max(cursor, impact) + 0.15
			lastBlow = t
			col := sideCol(ev.Player)
			// Keep drawing it (with its final, empty hull) until it blows up.
			if c := card(ev.Card); c != nil {
				gc := *c
				gc.Zone, gc.Hull = engine.ZoneBoard, min(gc.Hull, 0)
				tl.ghosts = append(tl.ghosts, ghost{card: gc, r: r, until: t})
			}
			at(t, func(now float64) {
				an.add(effect{kind: fxExplosion, t0: now, dur: 1.1, a: [2]float64{r.CX(), r.CY()}, r: r, col: col})
				an.shake = math.Max(an.shake, 10)
				an.glitch = 1
			})
			cursor = t + 0.25

		case engine.EvCardPlayed:
			c := card(ev.Card)
			if c == nil {
				continue
			}
			if ev.Row != engine.RowNone { // a ship deployed: it materialises in its slot
				t := cursor
				r := newRects[ev.Card]
				col := sideCol(ev.Player)
				at(t, func(now float64) {
					an.appear[ev.Card] = now
					an.add(effect{kind: fxMaterialise, t0: now, dur: 0.7, r: r, col: col})
				})
				cursor += 0.3
			} else { // an order: its name flashes up
				name, col := strings.ToUpper(c.Def.Name), sideCol(ev.Player)
				t := cursor
				at(t, func(now float64) {
					an.add(effect{kind: fxOrder, t0: now, dur: 1.4, screen: true, text: name, col: col})
				})
				cursor += 0.35
			}

		case engine.EvChoiceMade:
			if r, ok := rectOf(ev.Target.Card); ok && ev.Target.Kind == engine.TargetShip {
				col := sideCol(ev.Player)
				at(cursor, func(now float64) {
					an.add(effect{kind: fxLockOn, t0: now, dur: 0.5, r: r, col: col})
				})
				cursor += 0.3
			}

		case engine.EvMoveOrdered:
			r, ok := rectOf(ev.Card)
			if !ok {
				continue
			}
			var dest float64
			for _, col := range columns(m.Me) {
				if col.Owner == ev.Player && col.Row == ev.Row {
					dest = col.R.CX()
				}
			}
			col := sideCol(ev.Player)
			at(cursor, func(now float64) {
				an.add(effect{kind: fxMoveArrow, t0: now, dur: 1.3, a: [2]float64{r.CX(), r.CY()}, b: [2]float64{dest, r.CY()}, col: col})
			})
			cursor += 0.3

		case engine.EvShipArrived:
			// The ship slides over by itself once the view switches; add a
			// pulse where it lands.
			if r, ok := newRects[ev.Card]; ok {
				col := sideCol(ev.Player)
				at(cursor, func(now float64) {
					an.add(effect{kind: fxPulse, t0: now + 0.3, dur: 0.6, r: r, col: col})
				})
			}

		case engine.EvOvercharged:
			// A friendly boost: no torpedo, just a bright double pulse.
			t := cursor + 0.2
			firstImpact(t)
			if r, ok := rectOf(ev.Target.Card); ok {
				at(t, func(now float64) {
					an.add(effect{kind: fxPulse, t0: now, dur: 0.9, r: r, col: colWhite})
					an.add(effect{kind: fxPulse, t0: now + 0.25, dur: 0.9, r: r, col: rgb(0xB8F3FF)})
				})
			}
			number(t, ev.Target, fmt.Sprintf("SHIELDS %d", ev.Amount), rgb(0xB8F3FF))
			cursor = t

		case engine.EvSuppliesSpent:
			number(cursor+0.1, ev.Target, fmt.Sprintf("-%d SUP", ev.Amount), colDim)

		case engine.EvDisabled:
			t := landing(ev)
			firstImpact(t)
			if p, ok := aim(ev.Target); ok {
				at(t, func(now float64) {
					an.add(effect{kind: fxShieldHit, t0: now, dur: 0.7, a: p, col: rgb(0xC9A7FF)})
					an.glitch = math.Max(an.glitch, 0.6)
				})
			}
			number(t, ev.Target, "DISABLED", rgb(0xC9A7FF))

		case engine.EvArmorReduced:
			t := landing(ev)
			firstImpact(t)
			if p, ok := aim(ev.Target); ok {
				at(t, func(now float64) {
					an.add(effect{kind: fxArmorHit, t0: now, dur: 0.6, a: p, col: colAmber})
				})
			}
			number(t, ev.Target, fmt.Sprintf("ARMOR %d", ev.Amount), colAmber)

		case engine.EvShieldsUp:
			if r, ok := rectOf(ev.Card); ok {
				at(cursor, func(now float64) {
					an.add(effect{kind: fxPulse, t0: now, dur: 0.7, r: r, col: rgb(0xB8F3FF)})
				})
			}

		case engine.EvTurnStarted:
			text, col := "ENEMY TURN", colAmber
			if ev.Player == m.Me {
				text, col = "YOUR TURN", colCyan
			}
			at(cursor, func(now float64) {
				an.add(effect{kind: fxBanner, t0: now, dur: 1.5, screen: true, text: text, col: col})
			})
			cursor += 0.2
		}
	}

	// Steps were added in event order; play them in time order.
	sort.SliceStable(tl.steps, func(i, j int) bool { return tl.steps[i].at < tl.steps[j].at })
	for _, st := range tl.steps {
		tl.end = math.Max(tl.end, st.at)
	}

	// The board switches to the new view when the first blow lands;
	// destroyed ships stay as ghosts until their own explosion.
	switch {
	case impact >= 0:
		tl.switchAt = impact + 0.05
	case lastBlow >= 0:
		tl.switchAt = lastBlow
	}
	tl.end = math.Max(math.Max(cursor, tl.switchAt), tl.end) + 0.1
	return tl
}

// weaponLook picks how a weapon's shot looks from its name, and how long
// the shot takes to arrive.
func weaponLook(name string) (fxKind, float64) {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "laser") || strings.Contains(n, "defense") || strings.Contains(n, "beam"):
		return fxBeam, 0.12
	case strings.Contains(n, "missile") || strings.Contains(n, "torpedo") || strings.Contains(n, "rocket"):
		return fxMissile, 0.45
	}
	return fxTracer, 0.3
}

// ---- Drawing effects --------------------------------------------------------

// drawTableFX draws the effects that live on the table.
func (an *Anim) drawTableFX(c Canvas, m *Model) {
	c.Dst.Clear()
	now := an.now

	// Steady pulses on whatever is selected or can be clicked.
	pulse := 0.5 + 0.5*math.Sin(now*4)
	look := an.look(m)
	if s := m.Selected(); s != nil {
		r, _ := look(s.ID)
		c.Stroke(r.Inset(-3-2*pulse), 1.5, fade(colCyan, 0.25+0.3*pulse))
	}
	if m.G != nil && !an.Busy() {
		for _, pid := range []engine.PlayerID{0, 1} {
			for _, id := range m.G.Players[pid].Board {
				if m.Targetable(engine.ShipTarget(id)) {
					r, _ := look(id)
					tint := colAmber
					if pid == m.Me {
						tint = colCyan
					}
					c.Stroke(r.Inset(-2-3*pulse), 1.5, fade(tint, 0.2+0.35*pulse))
				}
			}
		}
	}

	for i := range an.effects {
		e := &an.effects[i]
		p := e.progress(now)
		if p < 0 || e.screen {
			continue
		}
		drawEffect(c, e, p)
	}
}

func lerp(a, b [2]float64, t float64) (float64, float64) {
	return a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t
}

func easeOut(t float64) float64 { return 1 - (1-t)*(1-t) }

// rnd is a repeatable pseudo-random number in 0..1.
func rnd(x float64) float64 {
	v := math.Sin(x*12.9898) * 43758.5453
	return v - math.Floor(v)
}

func drawEffect(c Canvas, e *effect, p float64) {
	switch e.kind {
	case fxBeam:
		// Full-length beam that flares then thins out.
		a := 1 - p
		c.Line(e.a[0], e.a[1], e.b[0], e.b[1], 10*a, fade(e.col, 0.18*a))
		c.Line(e.a[0], e.a[1], e.b[0], e.b[1], 3.5*a+0.5, fade(e.col, a))
		c.Line(e.a[0], e.a[1], e.b[0], e.b[1], 1.2, fade(colWhite, a))

	case fxTracer:
		// Three bolts, one after another.
		travel := e.dur - 0.15
		for i := 0; i < 3; i++ {
			t := (p*e.dur - float64(i)*0.05) / travel
			if t < 0 || t > 1 {
				continue
			}
			x, y := lerp(e.a, e.b, t)
			tx, ty := lerp(e.a, e.b, math.Max(0, t-0.08))
			c.Line(tx, ty, x, y, 3, fade(e.col, 0.9))
			c.Circle(x, y, 2.5, colWhite)
		}

	case fxMissile:
		// A dot on a gentle arc, leaving a fading trail.
		travel := e.dur - 0.15
		t := math.Min(1, p*e.dur/travel)
		fadeOut := 1 - clamp01((p*e.dur-travel)/0.15) // the trail fades once it lands
		arc := func(t float64) (float64, float64) {
			x, y := lerp(e.a, e.b, t)
			return x, y - math.Sin(t*math.Pi)*40
		}
		for k := 0; k < 10; k++ {
			t1 := t - float64(k)*0.025
			t2 := t1 - 0.025
			if t2 < 0 {
				break
			}
			x1, y1 := arc(t1)
			x2, y2 := arc(t2)
			c.Line(x2, y2, x1, y1, 3, fade(e.col, 0.7*(1-float64(k)/10)*fadeOut))
		}
		if t < 1 {
			x, y := arc(t)
			c.Circle(x, y, 6, fade(e.col, 0.3))
			c.Circle(x, y, 3, colWhite)
		}

	case fxMuzzle:
		c.Circle(e.a[0], e.a[1], 4+10*p, fade(colWhite, 0.6*(1-p)))
		c.Circle(e.a[0], e.a[1], 8+14*p, fade(e.col, 0.25*(1-p)))

	case fxShieldHit:
		rad := 20 + 40*easeOut(p)
		c.Ring(e.a[0], e.a[1], rad, 3*(1-p)+1, fade(e.col, 0.9*(1-p)))
		c.Ring(e.a[0], e.a[1], rad*0.7, 1.5, fade(e.col, 0.5*(1-p)))
		c.Circle(e.a[0], e.a[1], rad*0.8, fade(e.col, 0.12*(1-p)))

	case fxHullHit:
		c.Fill(e.r, fade(e.col, 0.35*(1-p)))
		sparks(c, e, p, 7, 40, colRed)

	case fxArmorHit:
		sparks(c, e, p, 5, 26, e.col)

	case fxNumber:
		a := 1.0
		if p > 0.55 {
			a = 1 - (p-0.55)/0.45
		}
		y := e.a[1] - 34*easeOut(p)
		c.TextMid(e.text, head(30), e.a[0]+1, y+1, Center, fade(colBG, 0.8*a))
		c.TextMid(e.text, head(30), e.a[0], y, Center, fade(e.col, a))

	case fxExplosion:
		x, y := e.a[0], e.a[1]
		core := 1 - p
		c.Circle(x, y, 14+40*easeOut(math.Min(1, p*2)), fade(colWhite, 0.8*math.Max(0, 1-p*2.5)))
		c.Circle(x, y, 20+50*easeOut(p), fade(rgb(0xFFB547), 0.35*core))
		c.Ring(x, y, 30+80*easeOut(p), 4*core+1, fade(e.col, 0.8*core))
		c.Ring(x, y, 20+50*easeOut(math.Min(1, p*1.4)), 2, fade(colWhite, 0.6*core))
		// Debris: short lines flying outwards.
		for i := 0; i < 12; i++ {
			ang := rnd(e.seed*31+float64(i)) * 2 * math.Pi
			sp := 40 + 70*rnd(e.seed*17+float64(i))
			d := sp * easeOut(p)
			x1, y1 := x+math.Cos(ang)*d, y+math.Sin(ang)*d
			x0, y0 := x+math.Cos(ang)*(d-8), y+math.Sin(ang)*(d-8)
			c.Line(x0, y0, x1, y1, 2, fade(e.col, core))
		}
		// The slot burns out.
		c.Stroke(e.r, 2, fade(e.col, 0.6*core))

	case fxMaterialise:
		// A bright line sweeps down the slot, and the outline settles.
		y := e.r.Y + e.r.H*easeOut(math.Min(1, p*1.4))
		a := 1 - p
		c.Line(e.r.X, y, e.r.Right(), y, 3, fade(colWhite, 0.8*a))
		c.Line(e.r.X, y, e.r.Right(), y, 10, fade(e.col, 0.25*a))
		c.Stroke(e.r.Inset(-10*(1-easeOut(p))), 2, fade(e.col, 0.9*a))

	case fxLockOn:
		r := e.r.Inset(-24 * (1 - easeOut(p)))
		a := 1 - math.Max(0, p-0.6)/0.4
		brackets(c, r, 16, 2.5, fade(e.col, a))

	case fxMoveArrow:
		a := 1 - p
		x, _ := lerp(e.a, e.b, easeOut(math.Min(1, p*2)))
		y := e.a[1]
		const dash = 10.0
		dir := 1.0
		if e.b[0] < e.a[0] {
			dir = -1
		}
		for d := 0.0; d < math.Abs(x-e.a[0]); d += dash * 2 {
			c.Line(e.a[0]+dir*d, y, e.a[0]+dir*math.Min(d+dash, math.Abs(x-e.a[0])), y, 3, fade(e.col, 0.8*a))
		}
		c.Line(x, y, x-dir*12, y-9, 3, fade(e.col, a))
		c.Line(x, y, x-dir*12, y+9, 3, fade(e.col, a))

	case fxPulse:
		c.Stroke(e.r.Inset(-8*easeOut(p)), 2, fade(e.col, 0.8*(1-p)))
	}
}

func sparks(c Canvas, e *effect, p float64, n int, reach float64, col color.RGBA) {
	for i := 0; i < n; i++ {
		ang := rnd(e.seed*13+float64(i)) * 2 * math.Pi
		d := reach * easeOut(p) * (0.5 + rnd(e.seed*7+float64(i)))
		x, y := e.a[0]+math.Cos(ang)*d, e.a[1]+math.Sin(ang)*d
		x0, y0 := e.a[0]+math.Cos(ang)*d*0.6, e.a[1]+math.Sin(ang)*d*0.6
		c.Line(x0, y0, x, y, 2, fade(col, 1-p))
	}
	c.Circle(e.a[0], e.a[1], 10*(1-p), fade(colWhite, 0.8*(1-p)))
}

// brackets draws the four corners of r, like a target lock.
func brackets(c Canvas, r Rect, size, w float64, col color.Color) {
	x0, y0, x1, y1 := r.X, r.Y, r.Right(), r.Bottom()
	c.Line(x0, y0, x0+size, y0, w, col)
	c.Line(x0, y0, x0, y0+size, w, col)
	c.Line(x1, y0, x1-size, y0, w, col)
	c.Line(x1, y0, x1, y0+size, w, col)
	c.Line(x0, y1, x0+size, y1, w, col)
	c.Line(x0, y1, x0, y1-size, w, col)
	c.Line(x1, y1, x1-size, y1, w, col)
	c.Line(x1, y1, x1, y1-size, w, col)
}

// drawScreenFX draws the effects that sit on the screen rather than the
// table: turn banners, order names, the fleet boxes flashing.
func (an *Anim) drawScreenFX(c Canvas, h hud) {
	for i := range an.effects {
		e := &an.effects[i]
		p := e.progress(an.now)
		if p < 0 || !e.screen {
			continue
		}
		switch e.kind {
		case fxBanner:
			// Slides in, holds, fades.
			in := easeOut(math.Min(1, p*4))
			a := 1.0
			if p > 0.7 {
				a = 1 - (p-0.7)/0.3
			}
			cx, cy := 565.0, 430.0
			w := 1080 * in
			band := Rect{cx - w/2, cy - 34, w, 68}
			c.Fill(band, fade(rgb(0x03070D), 0.75*a))
			c.Line(band.X, band.Y, band.Right(), band.Y, 2, fade(e.col, a))
			c.Line(band.X, band.Bottom(), band.Right(), band.Bottom(), 2, fade(e.col, a))
			c.TextMid(e.text, head(44), cx+(1-in)*80, cy, Center, fade(e.col, a))
		case fxOrder:
			a := 1.0
			if p > 0.6 {
				a = 1 - (p-0.6)/0.4
			}
			in := easeOut(math.Min(1, p*5))
			cy := 430.0
			band := Rect{565 - 260*in, cy - 24, 520 * in, 48}
			c.Fill(band, fade(rgb(0x03070D), 0.8*a))
			c.Stroke(band, 1.5, fade(e.col, a))
			c.TextMid("ORDER · "+e.text, head(28), 565, cy, Center, fade(e.col, a))
		case fxBoxHit:
			box := h.EnemyBox
			if e.mine {
				box = h.MyBox
			}
			a := 1 - p
			c.Fill(box, fade(colRed, 0.3*a))
			c.Stroke(box.Inset(-6*easeOut(p)), 2, fade(colRed, a))
			c.TextMid(e.text, head(36), box.Right()-30, box.Bottom()+18-20*easeOut(p), Right, fade(colRed, a))
		}
	}
}
