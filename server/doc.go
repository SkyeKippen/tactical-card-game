// Package server will run matches (milestone 3). It owns the real Game,
// receives actions over WebSockets, calls engine.Apply, and sends each
// player a filtered view that hides the opponent's hand.
package server
