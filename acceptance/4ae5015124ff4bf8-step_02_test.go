// Package input handles keyboard controls for the Tetris game.
// It maps user inputs to actions like left, right, rotate, soft drop, hard drop, and quit.

package input

// Input represents a key press event from the user.
type Input struct {
    Key   rune
    State bool // true if pressed, false if released
}

// HandleInput processes keyboard events in the game loop.
// It returns an action based on the input (move left/right, rotate, drop, quit).
func HandleInput(input Input) Action {
    switch input.Key {
    case 'a', 'A':
        return Left
    case 'd', 'D':
        return Right
    case 'q', 'Q':
        return Rotate
    case 's', 'S':
        return SoftDrop
    case 'z', 'Z':
        return HardDrop
    case 'x', 'X':
        return Quit
    default:
        return NoAction
    }
}

// Action represents the type of game action triggered by input.
type Action int

const (
    NoAction Action = iota
    Left
    Right
    Rotate
    SoftDrop
    HardDrop
    Quit
)

// TestHandleInput verifies that inputs map correctly to actions.
func TestHandleInput(t *testing.T) {
    // Test left movement
    input := Input{Key: 'a'}
    action := HandleInput(input)
    if action != Left {
        t.Errorf("Expected Left for key 'a', got %v", action)
    }

    // Test right movement
    input = Input{Key: 'd'}
    action = HandleInput(input)
    if action != Right {
        t.Errorf("Expected Right for key 'd', got %v", action)
    }

    // Test rotation
    input = Input{Key: 'q'}
    action = HandleInput(input)
    if action != Rotate {
        t.Errorf("Expected Rotate for key 'q', got %v", action)
    }

    // Test soft drop
    input = Input{Key: 's'}
    action = HandleInput(input)
    if action != SoftDrop {
        t.Errorf("Expected SoftDrop for key 's', got %v", action)
    }

    // Test hard drop
    input = Input{Key: 'z'}
    action = HandleInput(input)
    if action != HardDrop {
        t.Errorf("Expected HardDrop for key 'z', got %v", action)
    }

    // Test quit
    input = Input{Key: 'x'}
    action = HandleInput(input)
    if action != Quit {
        t.Errorf("Expected Quit for key 'x', got %v", action)
    }

    // Test unknown key
    input = Input{Key: 'k'}
    action = HandleInput(input)
    if action != NoAction {
        t.Errorf("Expected NoAction for unknown key 'k', got %v", action)
    }
}