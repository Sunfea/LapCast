package input

// Controller injects pointer and keyboard events into the host OS.
type Controller interface {
	MoveRelative(dx, dy float64) error
	MouseButton(button string, pressed bool) error
	Scroll(dx, dy int) error
	Keysym(keysym int32, pressed bool) error
	Close() error
}
