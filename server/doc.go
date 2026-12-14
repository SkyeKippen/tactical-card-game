// Package server runs matches over WebSockets (milestone 3).
//
// The server is authoritative: it owns the only real engine.Game. Clients
// send actions; the server checks and applies them with Game.Apply, then
// sends each player a View filtered for them (see package protocol).
//
// How it's put together:
//
//	Server      an http.Handler. Each WebSocket connection sends one join
//	            message, then the connection is handed to a room.
//	room        two seats and one game. Each room runs in its own
//	            goroutine and is the only code that touches its Game, so
//	            no locks are needed around game state: connections talk to
//	            the room by sending it messages on a channel.
//	conn        one connected client: a reader loop that forwards its
//	            actions to the room, and a writer loop that sends whatever
//	            the room queues for it.
//
// A dropped player keeps their seat. Their client can rejoin with the
// token it got in the welcome message and carries on where it left off.
package server
