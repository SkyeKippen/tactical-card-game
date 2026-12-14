// Command holo is the graphical client: the game on a holo-table.
//
//	go run ./cmd/holo                                  connect screen, defaults filled in
//	go run ./cmd/holo -server mypc:9000 -name Skye     a different server
//	go run ./cmd/holo -server wss://game.example.com/play
//	go run ./cmd/holo -practice                        local game, you play both fleets
//	go run ./cmd/holo -demo                            the same, starting mid-battle
//
// On the table: click one of your ships to select it, pick a weapon on the
// right (or press 1-4), and the enemy rows it can reach light up; click a
// lit enemy to fire. Click a card in your hand to play it (ships then ask
// for a row). Right-click or Esc cancels.
package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"cardgame/client"
)

// defaultServer is the server filled in when there's no saved one. A
// build for friends can point it at your server:
//
//	go build -ldflags "-X main.defaultServer=wss://game.example.com/play" ./cmd/holo
//
// (scripts/build.sh does this when FLEET_SERVER is set).
var defaultServer = "localhost:8080"

func main() {
	var o client.Options
	flag.StringVar(&o.Server, "server", defaultServer, "server address (host:port, or a full ws:// or wss:// URL)")
	flag.StringVar(&o.Room, "room", "main", "room to join; the first two players in a room play each other")
	flag.StringVar(&o.Name, "name", os.Getenv("USER"), "your name, shown to your opponent")
	flag.BoolVar(&o.Practice, "practice", false, "start a local practice game (you play both fleets)")
	flag.BoolVar(&o.MidBattle, "demo", false, "start the practice game mid-battle, with ships on the table (implies -practice)")
	flag.Int64Var(&o.Seed, "seed", 0, "shuffle seed for -practice (0 = random)")
	flag.StringVar(&o.Shot, "shot", "", "testing: save a screenshot to this PNG after the -clicks, then quit")
	flag.IntVar(&o.ShotWait, "wait", 20, "testing: frames (1/60 s) between the last -clicks and the -shot")
	clicks := flag.String("clicks", "", `testing: screen points to click before -shot, e.g. "600,400 1200,300"`)
	flag.Parse()

	// Boxes not given on the command line start with what was typed last time.
	set := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { set[f.Name] = true })
	saved := client.LoadSettings()
	for _, f := range []struct {
		flag  string
		dst   *string
		saved string
	}{{"server", &o.Server, saved.Server}, {"room", &o.Room, saved.Room}, {"name", &o.Name, saved.Name}} {
		if !set[f.flag] && f.saved != "" {
			*f.dst = f.saved
		}
	}

	o.Practice = o.Practice || o.MidBattle
	for _, p := range strings.Fields(*clicks) {
		x, y, ok := strings.Cut(p, ",")
		fx, err1 := strconv.ParseFloat(x, 64)
		fy, err2 := strconv.ParseFloat(y, 64)
		if !ok || err1 != nil || err2 != nil {
			fmt.Fprintf(os.Stderr, "error: bad click %q (want x,y)\n", p)
			os.Exit(2)
		}
		o.ShotClicks = append(o.ShotClicks, [2]float64{fx, fy})
	}

	app, err := client.New(o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}

	// 1440×900 is the layout size; the window starts at the largest size
	// that fits the monitor and can be resized freely (the picture scales).
	w, h := client.ScreenW, client.ScreenH
	if mw, mh := ebiten.Monitor().Size(); mw > 0 && mh > 0 {
		k := min(1, 0.92*float64(mw)/float64(w), 0.88*float64(mh)/float64(h))
		w, h = int(float64(w)*k), int(float64(h)*k)
	}
	ebiten.SetWindowSize(w, h)
	ebiten.SetWindowTitle("Fleet Commander · Holo-table")
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	if err := ebiten.RunGame(app); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
