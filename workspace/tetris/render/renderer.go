package render

type Renderer struct{}

func NewRenderer() *Renderer {
	return &Renderer{}
}

func (r *Renderer) Render(state interface{}) error {
	return nil
}

func (r *Renderer) Clear() error {
	return nil
}

func (r *Renderer) Restore() error {
	return nil
}
