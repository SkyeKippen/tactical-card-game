package client

import (
	"cardgame/version"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"cardgame/cards"
	"cardgame/engine"
	"cardgame/protocol"
)

// Options are the command-line settings (see cmd/holo).
type Options struct {
	Server, Room, Name string
	Practice           bool  // start a local practice game straight away
	MidBattle          bool  // practice game starts with fleets already deployed
	Seed               int64 // practice shuffle seed (0 = random)

	// For testing without a person at the mouse: click at these screen
	// points, one every few frames, then save a screenshot and quit.
	Shot       string
	ShotClicks [][2]float64
	ShotWait   int // frames after the last click before the screenshot
}

const tableSS = 2 // the flat table is drawn at twice its size (see drawProjected)

// App is the whole client: the connect screen, and the game once a view
// has arrived. It implements ebiten.Game.
type App struct {
	opts Options

	inGame bool
	conn   Conn

	// Connect screen.
	waiting    bool    // connected, waiting for an opponent (the guide shows)
	versionMsg string  // set when the server runs a different game version
	waitScroll float64 // how far the guide is scrolled while waiting
	waitH      float64 // the guide's height
	fields     [3]field
	focus      int
	status     string
	isError    bool

	// Game screen.
	m        Model
	proj     Projection
	table    *ebiten.Image
	fx       *ebiten.Image // the effects layer, added on top of the table
	an       *Anim
	drawn    tableKey // what the table image currently shows
	menu     menuState
	log      []string
	toast    string
	toastErr bool
	toastT   time.Time
	start    time.Time

	// The screen: the 1600×900 layout is drawn k times bigger, shifted by
	// (ox, oy) to centre it (see view). lw×lh is the real window in pixels.
	k, ox, oy float64
	lw, lh    int

	frame   int
	clickAt int
	mx, my  float64
	fakeBtn bool // a scripted click this frame (Options.ShotClicks)
}

// New loads fonts, cards and the shader and returns a ready App.
func New(o Options) (*App, error) {
	if err := loadFonts(); err != nil {
		return nil, fmt.Errorf("fonts: %w", err)
	}
	if err := loadShader(); err != nil {
		return nil, fmt.Errorf("shader: %w", err)
	}
	defs, err := cards.Core()
	if err != nil {
		return nil, err
	}
	a := &App{opts: o, start: time.Now()}
	a.m.Defs = defs
	a.fields = [3]field{{label: "SERVER", text: o.Server}, {label: "ROOM", text: o.Room}, {label: "CALLSIGN", text: o.Name}}
	a.proj = tableProjection()
	a.table = ebiten.NewImage(int(TableW*tableSS), int(TableH*tableSS))
	a.fx = ebiten.NewImage(int(TableW*tableSS), int(TableH*tableSS))
	a.an = newAnim()
	if o.Practice {
		a.practice()
	}
	return a, nil
}

// tableProjection places the tilted table in the space left of the
// sidebar, between the header and the log.
func tableProjection() Projection {
	p := Projection{
		TableW: TableW, TableH: TableH,
		Pivot:   [2]float64{TableW / 2, TableH * 0.55},
		TiltDeg: 25, Dist: 2400, Scale: 1.02,
	}
	// Centre it horizontally left of the sidebar and put its far edge at y=96.
	x0, y0, x1, _ := p.Bounds()
	p.Center[0] = (12+sideX-20)/2 - (x0+x1)/2
	p.Center[1] = 96 - y0
	return p
}

// Layout asks for the window's real pixel size, so everything is drawn
// sharp at whatever size the window is (1080p, 1440p, a HiDPI screen)
// instead of drawn at 1600×900 and stretched.
func (a *App) Layout(w, h int) (int, int) {
	d := ebiten.Monitor().DeviceScaleFactor()
	a.lw, a.lh = max(1, int(float64(w)*d)), max(1, int(float64(h)*d))
	return a.lw, a.lh
}

// view works out the scale and offset that fit the ScreenW×ScreenH layout
// into a w×h picture, with dark bars at the sides if the shapes differ.
func (a *App) view(w, h int) {
	a.k = min(float64(w)/ScreenW, float64(h)/ScreenH)
	a.ox = (float64(w) - ScreenW*a.k) / 2
	a.oy = (float64(h) - ScreenH*a.k) / 2
}

// canvas draws on the screen in layout coordinates.
func (a *App) canvas(screen *ebiten.Image) Canvas {
	return Canvas{Dst: screen, S: a.k, OX: a.ox, OY: a.oy}
}

// ---- Update ---------------------------------------------------------------

func (a *App) Update() error {
	a.frame++
	x, y := ebiten.CursorPosition()
	if a.k <= 0 {
		a.view(ScreenW, ScreenH)
	}
	a.mx, a.my = (float64(x)-a.ox)/a.k, (float64(y)-a.oy)/a.k // in layout coordinates
	a.fakeBtn = false
	if err := a.scripted(); err != nil {
		return err
	}
	a.pump()
	a.an.tick(&a.m, a.applyUpdate)
	if a.inGame {
		a.updateGame()
	} else {
		a.updateConnect()
	}
	return nil
}

func (a *App) clicked() bool {
	return a.fakeBtn || inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
}

// pump handles every message waiting from the server.
func (a *App) pump() {
	if a.conn == nil {
		return
	}
	for {
		select {
		case msg, ok := <-a.conn.Incoming():
			if !ok {
				a.disconnected()
				return
			}
			a.receive(msg)
		default:
			return
		}
	}
}

func (a *App) receive(msg protocol.ServerMsg) {
	switch msg.Type {
	case protocol.TypeWelcome:
		a.setStatus(msg.Text, false)
		a.versionMsg = ""
		if msg.Version != "" && !version.Compatible(msg.Version, version.Number()) {
			a.versionMsg = fmt.Sprintf("Version mismatch: the server runs v%s, this game is %s. Rules may differ; update to match.", msg.Version, version.String())
			a.sayErr(a.versionMsg)
		}
	case protocol.TypeWaiting:
		a.setStatus(msg.Text, false)
		a.waiting = !a.inGame
	case protocol.TypeNotice:
		a.setStatus(msg.Text, false)
		if a.inGame {
			a.say(msg.Text)
		}
	case protocol.TypeError:
		if a.inGame {
			a.sayErr(msg.Text)
		} else {
			a.setStatus(msg.Text, true)
		}
	case protocol.TypeUpdate:
		if msg.View == nil {
			return
		}
		a.an.queue = append(a.an.queue, msg) // played by the animator, see anim.go
	}
}

// applyUpdate puts an update's view on the board. The animator calls it
// when the update's effects reach the moment the result lands.
func (a *App) applyUpdate(msg protocol.ServerMsg) {
	if err := a.m.SetView(msg.View); err != nil {
		a.sayErr(err.Error())
		return
	}
	if !a.inGame {
		a.inGame, a.log, a.waiting = true, nil, false
	}
	for _, ev := range msg.Events {
		if line := a.m.describe(ev); line != "" {
			a.log = append(a.log, line)
		}
	}
	if len(a.log) > 50 {
		a.log = a.log[len(a.log)-50:]
	}
}

func (a *App) disconnected() {
	err := a.conn.Err()
	a.conn = nil
	a.waiting = false
	switch {
	case a.inGame && a.m.G != nil && a.m.G.Over:
		a.say("The server closed the game.")
	case err != nil:
		a.inGame = false
		a.setStatus("Connection failed: "+err.Error(), true)
	default:
		a.inGame = false
		a.setStatus("The server closed the connection.", true)
	}
}

func (a *App) setStatus(s string, isErr bool) { a.status, a.isError = s, isErr }

// say shows a short message under the table for a few seconds; sayErr
// shows it in amber, for refused actions and other problems.
func (a *App) say(s string)    { a.toast, a.toastErr, a.toastT = s, false, time.Now() }
func (a *App) sayErr(s string) { a.toast, a.toastErr, a.toastT = s, true, time.Now() }

func (a *App) send(act *protocol.Action) {
	if act == nil || a.conn == nil {
		return
	}
	if err := a.conn.Send(*act); err != nil {
		a.sayErr(err.Error())
	}
}

func (a *App) connect() {
	if a.conn != nil {
		a.conn.Close()
	}
	server, room, name := a.fields[0].text, a.fields[1].text, a.fields[2].text
	if server == "" || room == "" {
		a.setStatus("Server and room can't be empty.", true)
		return
	}
	SaveSettings(Settings{Server: server, Room: room, Name: name})
	a.conn = Dial(server, room, name)
	a.waiting, a.waitScroll = false, 0
	a.setStatus("Connecting to "+ServerURL(server)+" ...", false)
}

func (a *App) practice() {
	if a.conn != nil {
		a.conn.Close()
	}
	c, err := Local(a.opts.Seed, a.opts.MidBattle)
	if err != nil {
		a.setStatus(err.Error(), true)
		return
	}
	a.conn = c
}

func (a *App) leaveGame() {
	if a.conn != nil {
		a.conn.Close()
		a.conn = nil
	}
	a.inGame = false
	a.m.Sel, a.m.Mode, a.m.Card, a.m.Inspect = 0, ModeIdle, 0, 0
	a.menu = menuState{}
	a.m.G = nil
	a.an = newAnim()
	a.setStatus("", false)
}

func (a *App) updateGame() {
	m := &a.m
	if m.G == nil {
		return
	}
	if m.G.Over {
		if a.clicked() && overButton().Contains(a.mx, a.my) {
			a.leaveGame()
		}
		return
	}
	if a.updateMenu() {
		return // the options menu or one of its windows took the input
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) || inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) {
		m.Cancel()
	}
	if a.an.Busy() {
		return // the last action is still landing on the board
	}
	for i, k := range []ebiten.Key{ebiten.Key1, ebiten.Key2, ebiten.Key3, ebiten.Key4} {
		if inpututil.IsKeyJustPressed(k) {
			m.ClickWeapon(i)
		}
	}
	if !a.clicked() {
		return
	}
	if r, ok := a.closeUpRect(); ok && r.Contains(a.mx, a.my) {
		m.Inspect = 0 // a click on the close-up closes it
		return
	}
	h := m.layoutHUD()
	if hit, ok := h.hit(m, a.mx, a.my); ok {
		switch {
		case hit.IsPlayer:
			a.send(m.ClickPlayer(hit.Player))
		case hit.Weapon >= 0:
			m.ClickWeapon(hit.Weapon)
		case hit.Move:
			m.ClickMove()
		case hit.End:
			a.send(m.ClickEnd())
		case hit.Card != 0:
			a.send(m.ClickHand(hit.Card))
		}
		return
	}
	if tx, ty, ok := a.proj.Unproject(a.mx, a.my); ok {
		th := m.hitTable(tx, ty)
		switch {
		case th.Ship != 0:
			a.send(m.ClickShip(th.Ship))
		case th.OK:
			if act := m.ClickColumn(th.Owner, th.Row); act != nil {
				a.send(act)
			} else if m.Mode == ModeIdle {
				m.Sel, m.Inspect = 0, 0 // clicking empty space clears the selection
			}
		}
	}
}

// hoverShip is the ship under the mouse, if any.
func (a *App) hoverShip() engine.InstanceID {
	if tx, ty, ok := a.proj.Unproject(a.mx, a.my); ok {
		return a.m.hitTable(tx, ty).Ship
	}
	return 0
}

// ---- Draw -------------------------------------------------------------------

func (a *App) Draw(screen *ebiten.Image) {
	b := screen.Bounds()
	a.view(b.Dx(), b.Dy())
	screen.Fill(colBG)
	if a.inGame && a.m.G != nil {
		a.drawGame(screen)
	} else {
		a.drawConnect(screen)
	}
}

func (a *App) drawGame(screen *ebiten.Image) {
	m := &a.m
	c := a.canvas(screen)
	// Redraw the flat table only when something on it changed (or ships
	// are sliding or fading in): it's the most expensive part of the frame.
	key := tableKey{m.G, m.Sel, m.Weapon, m.Mode, m.Card, a.hoverShip()}
	if key != a.drawn || a.an.gliding(m) {
		tc := Canvas{S: tableSS, Dst: a.table}
		m.drawTable(tc, key.hover, a.an.look(m))
		for _, g := range a.an.ghosts {
			if a.an.now < g.until { // after that it has exploded
				m.drawShip(tc, g.r, &g.card, false)
			}
		}
		a.drawn = key
	}
	a.an.drawTableFX(Canvas{S: tableSS, Dst: a.fx}, m)

	// Screen shake: nudge the whole table a little, in a jittery direction.
	p := a.proj
	if a.an.shake > 0.3 {
		p.Center[0] += (rnd(a.an.now*91) - 0.5) * 2 * a.an.shake
		p.Center[1] += (rnd(a.an.now*57) - 0.5) * 2 * a.an.shake
	}
	p.Center = [2]float64{p.Center[0]*a.k + a.ox, p.Center[1]*a.k + a.oy} // to real pixels
	p.Scale *= a.k
	p.drawProjected(screen, a.table, a.fx, tableSS, [3]float32{0.37, 0.89, 1}, a.an.now, a.an.glitch)

	h := m.layoutHUD()
	m.drawHUD(c, h, a.mx, a.my, a.an.handProgress)
	if !a.an.Busy() {
		a.drawCloseUp(c)
	}
	a.an.drawScreenFX(c, h)

	// Under the table: what to do next, a toast, and the last log lines.
	y := 812.0
	c.Text(m.Hint(), body(17), 40, y, Left, colInk)
	if a.toast != "" && time.Since(a.toastT) < 5*time.Second {
		ink := colSoft
		if a.toastErr {
			ink = colAmber
		}
		c.Text(a.toast, body(17), sideX-24, y, Right, ink)
	}
	n := min(len(a.log), 3)
	for i, line := range a.log[len(a.log)-n:] {
		c.Text(Fit(line, mono(11.5), sideX-80), mono(11.5), 40, y+28+float64(i)*16, Left, fade(colSoft, 0.55+0.15*float64(i)))
	}

	if m.G.Over {
		a.drawGameOver(c)
	} else {
		a.drawMenu(screen, c)
	}
}

// tableKey is everything the flat table's picture depends on. A new view
// always brings a new *engine.Game, so comparing the pointer is enough.
type tableKey struct {
	g      *engine.Game
	sel    engine.InstanceID
	weapon int
	mode   Mode
	card   engine.InstanceID
	hover  engine.InstanceID
}

func overButton() Rect { return Rect{ScreenW/2 - 140 - 150, 520, 280, 52} }

func (a *App) drawGameOver(c Canvas) {
	g := a.m.G
	c.Fill(Rect{0, 0, ScreenW, ScreenH}, rgba(0x03070D, 0.6))
	title, ink := "DEFEAT", colAmber
	switch {
	case g.Draw:
		title, ink = "DRAW", colInk
	case g.Winner == a.m.Me:
		title, ink = "VICTORY", colCyan
	}
	cx := ScreenW/2 - 150.0
	box := Rect{cx - 260, 330, 520, 270}
	c.Glow(box, ink, 14)
	c.Fill(box, rgba(0x03070D, 0.9))
	c.Stroke(box, 1.5, ink)
	c.Text(title, head(64), cx, 360, Center, ink)
	c.Text("The battle is over.", body(18), cx, 450, Center, colSoft)
	b := overButton()
	button(c, b, true, b.Contains(a.mx, a.my), true)
	c.TextMid("BACK TO MENU", head(18), b.CX(), b.CY(), Center, colCyan)
}

// ---- Testing aid: scripted clicks and a screenshot ---------------------

const shotEvery = 45 // frames between scripted clicks (lets animations finish)

func (a *App) scripted() error {
	if a.opts.Shot == "" || a.frame < 30 {
		return nil
	}
	n := len(a.opts.ShotClicks)
	f := a.frame - 30
	if f%shotEvery == 0 && f/shotEvery < n {
		c := a.opts.ShotClicks[f/shotEvery]
		if debugFX {
			fmt.Fprintf(os.Stderr, "click %v at t=%.2f me=%d sel=%d busy=%v\n", c, a.an.now, a.m.Me, a.m.Sel, a.an.Busy())
		}
		a.mx, a.my, a.fakeBtn = c[0], c[1], true
		return nil
	}
	if n > 0 {
		last := a.opts.ShotClicks[n-1]
		a.mx, a.my = last[0], last[1] // keep the "mouse" where it last clicked
	}
	wait := a.opts.ShotWait
	if wait <= 0 {
		wait = 20
	}
	if f == max(0, n-1)*shotEvery+wait {
		w, h := a.lw, a.lh // the window's real size (the layout size before the first frame)
		if w == 0 {
			w, h = ScreenW, ScreenH
		}
		img := ebiten.NewImage(w, h)
		a.Draw(img)
		if err := savePNG(a.opts.Shot, img); err != nil {
			return err
		}
		return ebiten.Termination
	}
	return nil
}

func savePNG(path string, img *ebiten.Image) error {
	b := img.Bounds()
	rgba := image.NewRGBA(b)
	img.ReadPixels(rgba.Pix)
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return errors.Join(png.Encode(f, rgba), f.Close())
}
