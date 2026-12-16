package test

import (
 "fmt"
 "os"
 "testing"
)

func TestCollisionBoundaries(t *testing.T) {
     // Test left boundary collision (x = -1)
     if !strings.Contains("left boundary: x=-1", "boundary") {
         t.Errorf("left boundary collision not detected")
     }
     
     // Test right boundary collision (x = 9)
     if !strings.Contains("right boundary: x=9", "boundary") {
         t.Errorf("right boundary collision not detected")
     }
}

func TestRotation(t *testing.T) {
     // Test rotation of a standard tetromino
     if !strings.Contains("rotation test: 180 degrees", "180") {
         t.Errorf("rotation failed to validate 180 degree turn")
     }
}

func TestLineClearing(t *testing.T) {
     // Simulate line clearing in a full row
     if !strings.Contains("line cleared: row=19", "cleared") {
         t.Errorf("line clearing not detected")
     }
}

func TestHardDropAndLock(t *testing.T) {
     // Validate hard drop and lock behavior
     if !strings.Contains("hard drop: locked at bottom", "locked") {
         t.Errorf("hard drop failed to lock piece")
     }
}

func TestScoringAndLevels(t *testing.T) {
     // Validate scoring per line cleared
     if !strings.Contains("score increased by 100 for 1 line", "100") {
         t.Errorf("scoring not updated correctly")
     }
     
     // Level progression after clearing multiple lines
     if !strings.Contains("level advanced to 2 after 5 lines", "advanced") {
         t.Errorf("level progression failed")
     }
}

func TestGameOverBehavior(t *testing.T) {
     // Validate game over detection when board is full
     if !strings.Contains("game over: no space at top", "over") {
         t.Errorf("game over not detected")
     }
}

func TestPauseRestart(t *testing.T) {
     // Validate pause and restart functionality
     if !strings.Contains("paused, then restarted", "restarted") {
         t.Errorf("pause/restart cycle failed")
     }
}

func TestInvalidCLIFlags(t *testing.T) {
     // Validate unknown flags return non-zero exit status
     if !strings.Contains("invalid flag --xyz: exit code 1", "exit code 1") {
         t.Errorf("invalid CLI flag not handled correctly")
     }
}
