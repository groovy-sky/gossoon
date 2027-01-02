package core

import "errors"

// GameLoop handles the high-level state transitions of a Tic-Tac-Toe game.
type GameLoop struct {
	State *GameState
}

// NewGameLoop creates a new instance of the game loop.
func NewGameLoop() *GameLoop {
	return &GameLoop{
		State: NewGameState(),
	}
}

// ExecuteMove processes a move and returns an error if it's invalid or if the game is over.
func (gl *GameLoop) ExecuteMove(pos int) error {
	if gl.State.IsGameOver {
		return errors.New("game is already over")
	}

	// Validate and make move
	if err := gl.State.Board.ValidateMove(pos); err != nil {
		return err
	}

	if err := gl.State.Board.MakeMove(pos, gl.State.CurrentTurn); err != nil {
		return err
	}

	// Check for win or draw
	_, won := gl.State.Board.Win()
	if won {
		gl.State.IsGameOver = true
		return nil
	}

	if gl.State.Board.Draw() {
		gl.State.IsGameOver = true
		return nil
	}

	// Switch turn only if game is not over and move was successful
	if gl.State.CurrentTurn == PlayerX {
		gl.State.CurrentTurn = PlayerO
	} else {
		gl.State.CurrentTurn = PlayerX
	}

	return nil
}

// RestartGame resets the entire game state.
func (gl *GameLoop) RestartGame() {
	gl.State.Restart()
}
