package input

type InputHandler struct{}

func NewInputHandler() *InputHandler {
	return &InputHandler{}
}

func (h *InputHandler) GetKey() (string, error) {
	return "", nil
}
