//go:build linux

package capture

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/Sunfea/lapcast/internal/config"
	"github.com/Sunfea/lapcast/internal/input"
)

const (
	portalDest         = "org.freedesktop.portal.Desktop"
	portalPath         = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	screenCastIface    = "org.freedesktop.portal.ScreenCast"
	remoteDesktopIface = "org.freedesktop.portal.RemoteDesktop"
	sessionIface       = "org.freedesktop.portal.Session"
	requestIface       = "org.freedesktop.portal.Request"
)

type waylandPortalSession struct {
	conn          *dbus.Conn
	sessionHandle dbus.ObjectPath
	pwFile        *os.File
	nodeID        uint32
	cursor        bool
	control       bool
	inputCtrl     input.Controller
}

func (w *waylandPortalSession) close() {
	if w == nil {
		return
	}
	if w.inputCtrl != nil {
		_ = w.inputCtrl.Close()
		w.inputCtrl = nil
	}
	if w.pwFile != nil {
		_ = w.pwFile.Close()
		w.pwFile = nil
	}
	if w.conn != nil {
		if w.sessionHandle != "" {
			obj := w.conn.Object(portalDest, w.sessionHandle)
			_ = obj.Call(sessionIface+".Close", 0).Err
		}
		_ = w.conn.Close()
		w.conn = nil
	}
}

func openWaylandPortalSession(cursor bool, withControl bool) (*waylandPortalSession, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("connect session dbus: %w", err)
	}

	cleanup := true
	session := &waylandPortalSession{
		conn:    conn,
		cursor:  cursor,
		control: withControl,
	}
	defer func() {
		if cleanup {
			session.close()
		}
	}()

	if err := conn.AddMatchSignal(
		dbus.WithMatchInterface(requestIface),
		dbus.WithMatchMember("Response"),
	); err != nil {
		return nil, fmt.Errorf("dbus match signal: %w", err)
	}

	sigCh := make(chan *dbus.Signal, 16)
	conn.Signal(sigCh)
	defer conn.RemoveSignal(sigCh)

	portal := conn.Object(portalDest, portalPath)
	senderName := senderObjectSegment(conn)

	createIface := screenCastIface
	startIface := screenCastIface
	if withControl {
		createIface = remoteDesktopIface
		startIface = remoteDesktopIface
	}

	// 1. CreateSession (RemoteDesktop when --control, ScreenCast otherwise)
	createToken := randomToken("sm_req_")
	sessionToken := randomToken("sm_sess_")
	createReqPath := expectedRequestPath(senderName, createToken)

	var actualCreatePath dbus.ObjectPath
	if err := portal.Call(
		createIface+".CreateSession",
		0,
		map[string]dbus.Variant{
			"handle_token":         dbus.MakeVariant(createToken),
			"session_handle_token": dbus.MakeVariant(sessionToken),
		},
	).Store(&actualCreatePath); err != nil {
		return nil, fmt.Errorf("portal %s.CreateSession: %w", createIface, err)
	}

	createRes, err := waitPortalResponse(sigCh, createReqPath, actualCreatePath, 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("portal CreateSession response: %w", err)
	}

	sessHandleStr, ok := createRes["session_handle"].Value().(string)
	if !ok || sessHandleStr == "" {
		return nil, fmt.Errorf("portal CreateSession missing session_handle")
	}
	session.sessionHandle = dbus.ObjectPath(sessHandleStr)

	// 2. SelectDevices (only when --control is enabled: Keyboard 1 | Pointer 2 = 3)
	if withControl {
		devToken := randomToken("sm_req_")
		devReqPath := expectedRequestPath(senderName, devToken)

		var actualDevPath dbus.ObjectPath
		if err := portal.Call(
			remoteDesktopIface+".SelectDevices",
			0,
			session.sessionHandle,
			map[string]dbus.Variant{
				"handle_token": dbus.MakeVariant(devToken),
				"types":        dbus.MakeVariant(uint32(3)),
			},
		).Store(&actualDevPath); err != nil {
			return nil, fmt.Errorf("portal RemoteDesktop.SelectDevices: %w", err)
		}

		if _, err := waitPortalResponse(sigCh, devReqPath, actualDevPath, 10*time.Second); err != nil {
			return nil, fmt.Errorf("portal SelectDevices response: %w", err)
		}
	}

	// 3. ScreenCast.SelectSources on the same session_handle
	selectToken := randomToken("sm_req_")
	selectReqPath := expectedRequestPath(senderName, selectToken)

	cursorMode := uint32(1) // Hidden
	if cursor {
		cursorMode = 2 // Embedded
	}

	var actualSelectPath dbus.ObjectPath
	if err := portal.Call(
		screenCastIface+".SelectSources",
		0,
		session.sessionHandle,
		map[string]dbus.Variant{
			"handle_token": dbus.MakeVariant(selectToken),
			"types":        dbus.MakeVariant(uint32(1)), // Monitor
			"cursor_mode":  dbus.MakeVariant(cursorMode),
			"multiple":     dbus.MakeVariant(false),
		},
	).Store(&actualSelectPath); err != nil {
		return nil, fmt.Errorf("portal ScreenCast.SelectSources: %w", err)
	}

	if _, err := waitPortalResponse(sigCh, selectReqPath, actualSelectPath, 10*time.Second); err != nil {
		return nil, fmt.Errorf("portal SelectSources response: %w", err)
	}

	// 4. Start (RemoteDesktop.Start when --control, ScreenCast.Start otherwise)
	startToken := randomToken("sm_req_")
	startReqPath := expectedRequestPath(senderName, startToken)

	var actualStartPath dbus.ObjectPath
	if err := portal.Call(
		startIface+".Start",
		0,
		session.sessionHandle,
		"",
		map[string]dbus.Variant{
			"handle_token": dbus.MakeVariant(startToken),
		},
	).Store(&actualStartPath); err != nil {
		return nil, fmt.Errorf("portal %s.Start: %w", startIface, err)
	}

	startRes, err := waitPortalResponse(sigCh, startReqPath, actualStartPath, 60*time.Second)
	if err != nil {
		return nil, fmt.Errorf("portal Start response: %w", err)
	}

	nodeID, err := extractNodeID(startRes)
	if err != nil {
		return nil, err
	}
	session.nodeID = nodeID

	// 5. ScreenCast.OpenPipeWireRemote on the same session_handle
	var pwFD dbus.UnixFD
	if err := portal.Call(
		screenCastIface+".OpenPipeWireRemote",
		0,
		session.sessionHandle,
		map[string]dbus.Variant{},
	).Store(&pwFD); err != nil {
		return nil, fmt.Errorf("portal OpenPipeWireRemote: %w", err)
	}

	session.pwFile = os.NewFile(uintptr(pwFD), "pipewire-remote")
	if session.pwFile == nil {
		return nil, fmt.Errorf("invalid PipeWire file descriptor")
	}

	if withControl {
		session.inputCtrl = input.NewWaylandController(conn, session.sessionHandle)
	}

	cleanup = false
	return session, nil
}

func buildWaylandMJPEGCommand(gstPath string, cfg config.State, session *waylandPortalSession) *exec.Cmd {
	caps := fmt.Sprintf(
		"video/x-raw,width=%d,height=%d,framerate=%d/1",
		cfg.ScaleWidth(),
		cfg.ScaleHeight(),
		cfg.FPS,
	)

	args := []string{
		"-q",
		"pipewiresrc",
		"fd=3",
		fmt.Sprintf("path=%d", session.nodeID),
		"do-timestamp=true",
		"!", "videoconvert",
		"!", "videoscale",
		"!", "videorate",
		"!", caps,
		"!", "jpegenc", "quality=80",
		"!", "fdsink", "fd=1",
	}

	cmd := exec.Command(gstPath, args...)
	cmd.ExtraFiles = []*os.File{session.pwFile}
	return cmd
}

func buildWaylandRawCommand(gstPath string, cfg config.State, session *waylandPortalSession) *exec.Cmd {
	caps := fmt.Sprintf(
		"video/x-raw,format=I420,width=%d,height=%d,framerate=%d/1",
		cfg.ScaleWidth(),
		cfg.ScaleHeight(),
		cfg.FPS,
	)

	args := []string{
		"-q",
		"pipewiresrc",
		"fd=3",
		fmt.Sprintf("path=%d", session.nodeID),
		"do-timestamp=true",
		"!", "videoconvert",
		"!", "videoscale",
		"!", "videorate",
		"!", caps,
		"!", "fdsink", "fd=1",
	}

	cmd := exec.Command(gstPath, args...)
	cmd.ExtraFiles = []*os.File{session.pwFile}
	return cmd
}

func senderObjectSegment(conn *dbus.Conn) string {
	names := conn.Names()
	if len(names) == 0 {
		return ""
	}
	s := strings.TrimPrefix(names[0], ":")
	return strings.ReplaceAll(s, ".", "_")
}

func expectedRequestPath(senderSegment, token string) dbus.ObjectPath {
	return dbus.ObjectPath(fmt.Sprintf("/org/freedesktop/portal/desktop/request/%s/%s", senderSegment, token))
}

func randomToken(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func waitPortalResponse(
	sigCh <-chan *dbus.Signal,
	expectedPath dbus.ObjectPath,
	actualPath dbus.ObjectPath,
	timeout time.Duration,
) (map[string]dbus.Variant, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("timed out waiting for portal dialog/response")
		case sig := <-sigCh:
			if sig == nil || sig.Name != requestIface+".Response" {
				continue
			}
			if sig.Path != expectedPath && sig.Path != actualPath {
				continue
			}
			if len(sig.Body) < 2 {
				return nil, fmt.Errorf("malformed portal response")
			}
			code, _ := sig.Body[0].(uint32)
			results, _ := sig.Body[1].(map[string]dbus.Variant)
			switch code {
			case 0:
				return results, nil
			case 1:
				return nil, fmt.Errorf("screen share cancelled by user")
			default:
				return nil, fmt.Errorf("portal returned error code %d", code)
			}
		}
	}
}

func extractNodeID(results map[string]dbus.Variant) (uint32, error) {
	raw, ok := results["streams"]
	if !ok {
		return 0, fmt.Errorf("portal Start response missing streams")
	}

	streams, ok := raw.Value().([][]interface{})
	if !ok || len(streams) == 0 || len(streams[0]) == 0 {
		return 0, fmt.Errorf("portal Start returned no PipeWire streams")
	}

	nodeID, ok := streams[0][0].(uint32)
	if !ok {
		return 0, fmt.Errorf("unexpected PipeWire node_id type %T", streams[0][0])
	}
	return nodeID, nil
}
