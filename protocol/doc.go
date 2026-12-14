// Package protocol holds the messages sent between client and server.
// Both sides import it, so they always agree on the format.
//
// Every message is one JSON object sent as one WebSocket text message.
//
// Client -> server (ClientMsg):
//
//	{"type":"join",   "join":   {"room":"main","name":"Skye"}}
//	{"type":"join",   "join":   {"room":"main","token":"..."}}       rejoin after a dropped connection
//	{"type":"action", "action": {"kind":"play","card":7,"row":2}}
//
// Server -> client (ServerMsg):
//
//	welcome   you have a seat: which one, plus a token for rejoining
//	waiting   you're in the room, the other seat is still empty
//	update    the game changed: a fresh View plus the events that led to it
//	error     your last message was refused (e.g. "not your turn")
//	notice    something worth telling you ("Player 2 disconnected")
//
// The client never says who it is inside an action. The server fills in
// the player from the connection the action arrived on, so one player
// can't act for the other by editing a number.
package protocol
