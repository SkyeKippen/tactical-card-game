// Command server runs the game server. Players connect with cmd/client.
//
//	go run ./cmd/server                    listen on port 8080, every network interface
//	go run ./cmd/server -addr :9000        another port
//	go run ./cmd/server -seed 42           every game uses this shuffle (for testing)
//
// Over Tailscale, your friend connects to your machine's Tailscale name or
// 100.x.y.z address, e.g.  go run ./cmd/client -server mypc:8080
package main

import (
	"cardgame/version"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"cardgame/cards"
	"cardgame/server"
)

func main() {
	addr := flag.String("addr", ":8080", "address to listen on (host:port; empty host = all interfaces)")
	deck1 := flag.String("deck1", "starter", "deck for Player 1")
	deck2 := flag.String("deck2", "starter", "deck for Player 2")
	seed := flag.Int64("seed", 0, "shuffle seed for every game (0 = a new one each game)")
	showVersion := flag.Bool("version", false, "print the version and quit")
	flag.Parse()
	if *showVersion {
		fmt.Println("Fleet Commander server", version.String())
		return
	}

	if err := run(*addr, *deck1, *deck2, *seed); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(addr, deck1, deck2 string, seed int64) error {
	defs, err := cards.Core()
	if err != nil {
		return err
	}
	cfg := server.Config{Cards: defs}
	for i, id := range []string{deck1, deck2} {
		if cfg.Decks[i], err = cards.DeckList(id); err != nil {
			return err
		}
	}
	if seed != 0 {
		cfg.Seed = func() int64 { return seed }
	}

	mux := http.NewServeMux()
	mux.Handle("/play", server.New(cfg))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "Fleet Commander server. Connect with: go run ./cmd/client -server <this host:port>")
	})
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Printf("Fleet Commander server %s listening on %s (WebSocket path /play)", version.String(), addr)
	return srv.ListenAndServe()
}
