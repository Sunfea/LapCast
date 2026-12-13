//go:build linux

package input

import (
	"fmt"
	"sync/atomic"

	"github.com/godbus/dbus/v5"
)

const (
	portalDest        = "org.freedesktop.portal.Desktop"
	remoteDesktopIface = "org.freedesktop.portal.RemoteDesktop"
)

// WaylandController injects pointer and keyboard events through an active
// org.freedesktop.portal.RemoteDesktop D-Bus session.
type WaylandController struct {
	conn          *dbus.Conn
	sessionHandle dbus.ObjectPath
	closed        atomic.Bool
}

// NewWaylandController creates a WaylandController bound to an open portal session.
func NewWaylandController(conn *dbus.Conn, sessionHandle dbus.ObjectPath) *WaylandController {
	return &WaylandController{
		conn:          conn,
		sessionHandle: sessionHandle,
	}
}

func (w *WaylandController) obj() dbus.BusObject {
	return w.conn.Object(portalDest, dbus.ObjectPath("/org/freedesktop/portal/desktop"))
}

// MoveRelative injects relative pointer motion (dx, dy).
func (w *WaylandController) MoveRelative(dx, dy float64) error {
	if w.closed.Load() || w.conn == nil {
		return nil
	}
	return w.obj().Call(
		remoteDesktopIface+".NotifyPointerMotion",
		0,
		w.sessionHandle,
		map[string]dbus.Variant{},
		dx,
		dy,
	).Err
}

// MouseButton injects a pointer button press or release using Linux evdev codes.
func (w *WaylandController) MouseButton(button string, pressed bool) error {
	if w.closed.Load() || w.conn == nil {
		return nil
	}
	var code int32
	switch button {
	case "left", "":
		code = 272 // BTN_LEFT
	case "right":
		code = 273 // BTN_RIGHT
	case "middle":
		code = 274 // BTN_MIDDLE
	default:
		return fmt.Errorf("unknown mouse button %q", button)
	}

	var state uint32
	if pressed {
		state = 1
	}

	return w.obj().Call(
		remoteDesktopIface+".NotifyPointerButton",
		0,
		w.sessionHandle,
		map[string]dbus.Variant{},
		code,
		state,
	).Err
}

// Scroll injects discrete pointer axis scroll steps (vertical=0, horizontal=1).
func (w *WaylandController) Scroll(dx, dy int) error {
	if w.closed.Load() || w.conn == nil {
		return nil
	}
	if dy != 0 {
		if err := w.obj().Call(
			remoteDesktopIface+".NotifyPointerAxisDiscrete",
			0,
			w.sessionHandle,
			map[string]dbus.Variant{},
			uint32(0),
			int32(dy),
		).Err; err != nil {
			return err
		}
	}
	if dx != 0 {
		if err := w.obj().Call(
			remoteDesktopIface+".NotifyPointerAxisDiscrete",
			0,
			w.sessionHandle,
			map[string]dbus.Variant{},
			uint32(1),
			int32(dx),
		).Err; err != nil {
			return err
		}
	}
	return nil
}

// Keysym injects an X11 keysym press or release.
func (w *WaylandController) Keysym(keysym int32, pressed bool) error {
	if w.closed.Load() || w.conn == nil {
		return nil
	}
	var state uint32
	if pressed {
		state = 1
	}
	return w.obj().Call(
		remoteDesktopIface+".NotifyKeyboardKeysym",
		0,
		w.sessionHandle,
		map[string]dbus.Variant{},
		keysym,
		state,
	).Err
}

// Close marks the controller closed so no further input events are sent.
func (w *WaylandController) Close() error {
	w.closed.Store(true)
	return nil
}
