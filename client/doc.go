// Package client is the Ebitengine game client (milestone 4): the battle
// shown on a holo-table. It never changes game state itself: it sends
// actions to the server and draws the views that come back.
//
//	projection.go, holo.kage  the flat table tilted 25° by a shader, and clicks mapped back
//	table.go                  the flat table: six columns of ship slots
//	hud.go                    header, sidebar (your fleet, selected ship, hand, End Turn)
//	model.go                  selection, range highlighting, what a click means (no drawing)
//	anim.go                   turns each update's events into a timeline of effects (shots, hits, explosions)
//	closeup.go                the large close-up of a clicked ship
//	overlay.go                OPTIONS dropdown, How to play, Card encyclopedia
//	connect.go                the connect screen, and the guide while waiting for an opponent
//	conn.go                   the server connection, or a local practice game
//	app.go                    ties it together as an ebiten.Game
//	draw.go                   colours, fonts, drawing helpers, ship silhouettes
package client
