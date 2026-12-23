package main

import (
	"testing"
)

func TestControlHandling(t *testing.T) {
	t.Run("movement", func(t *testing.T) {
		if !game.CanMoveLeft() {
			t.Errorf("expected left movement to be possible")
		}
		if !game.CanMoveRight() {
			t.Errorf("expected right movement to be possible")
		}
	})

	t.Run("rotation", func(t *testing.T) {
		if err := game.Rotate(); err != nil {
			t.Errorf("unexpected rotation error: %v", err)
		}
	})

	t.Run("drop", func(t *testing.T) {
		game.SoftDrop()
		if game.Piece().Y() == 0 {
			t.Error("soft drop did not move piece down")
		}
	})

	t.Run("hard_drop", func(t *testing.T) {
		prevY := game.Piece().Y()
		game.HardDrop()
		if game.Piece().Y() == prevY {
			t.Error("hard drop did not move piece down")
		}
	})

	t.Run("pause", func(t *testing.T) {
		game.Pause()
		if !game.IsPaused() {
			t.Error("pause did not activate")
		}
	})

	t.Run("restart", func(t *testing.T) {
		game.Restart()
		if game.Score() != 0 {
			t.Errorf("expected score to reset, got %d", game.Score())
		}
	})
}
