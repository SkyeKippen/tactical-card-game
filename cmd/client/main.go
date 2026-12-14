// Command client plays a game against someone else on the game server.
//
//	go run ./cmd/client                                   localhost:8080, room "main"
//	go run ./cmd/client -server mypc:8080 -name Skye      a server over Tailscale
//	go run ./cmd/client -room rematch                     any room name; the first two in it play
//	go run ./cmd/client -colors classic -nocolor -noclear  same display options as the hotseat
//
// If the connection drops mid-game, the client reconnects by itself and
// picks up where it left off.
package main

import (
	"cardgame/version"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"cardgame/cards"
	"cardgame/netclient"
	"cardgame/protocol"
	"cardgame/textui"
)

func main() {
	addr := flag.String("server", "localhost:8080", "server address (host:port, or a full ws:// URL)")
	room := flag.String("room", "main", "room to join; the first two players in a room play each other")
	name := flag.String("name", os.Getenv("USER"), "your name, shown to your opponent")
	colors := flag.String("colors", textui.DefaultTheme, "color scheme: "+strings.Join(textui.ThemeNames(), ", "))
	noColor := flag.Bool("nocolor", false, "plain text, no colors")
	noClear := flag.Bool("noclear", false, "don't clear the screen and redraw after each change")
	showVersion := flag.Bool("version", false, "print the version and quit")
	flag.Parse()
	if *showVersion {
		fmt.Println("Fleet Commander terminal client", version.String())
		return
	}

	if *noColor || os.Getenv("NO_COLOR") != "" {
		*colors = "none"
	}
	if err := textui.UseTheme(*colors); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	if err := run(serverURL(*addr), *room, *name, !*noClear && isTerminal(os.Stdout)); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// serverURL accepts "host:port" as well as a full URL.
func serverURL(addr string) string {
	if strings.Contains(addr, "://") {
		return addr
	}
	return "ws://" + addr + "/play"
}

func run(url, room, name string, clear bool) error {
	defs, err := cards.Core()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	conn := netclient.New(url, protocol.Join{Room: room, Name: name})
	go conn.Run(ctx)

	r := &textui.Remote{
		Defs:        defs,
		In:          os.Stdin,
		Out:         os.Stdout,
		Incoming:    conn.Incoming,
		Send:        conn.Send,
		Interrupts:  interrupts(),
		ClearScreen: clear,
		Intro:       fmt.Sprintf("Fleet Commander · %s · room %q", url, room),
	}
	err = r.Run()
	cancel()                  // the player quit or the game ended: hang up
	for range conn.Incoming { // wait for the connection to close
	}
	if netErr := conn.Err(); err == nil && netErr != nil && !errors.Is(netErr, context.Canceled) {
		return netErr // e.g. the server couldn't be reached
	}
	return err
}

// interrupts catches Ctrl+C so the client can ask before exiting.
func interrupts() <-chan struct{} {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	out := make(chan struct{})
	go func() {
		for range sig {
			out <- struct{}{}
		}
	}()
	return out
}

func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}
