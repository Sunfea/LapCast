//go:build windows

package input

type noopController struct{}

// NewNoopController returns a no-op InputController stub for Windows builds.
func NewNoopController() Controller {
	return &noopController{}
}

func (n *noopController) MoveRelative(dx, dy float64) error          { return nil }
func (n *noopController) MouseButton(button string, pressed bool) error { return nil }
func (n *noopController) Scroll(dx, dy int) error                    { return nil }
func (n *noopController) Keysym(keysym int32, pressed bool) error    { return nil }
func (n *noopController) Close() error                               { return nil }
