package network

import (
	"fmt"
	"io"

	qrcode "github.com/skip2/go-qrcode"
)

// PrintConnectionInfo prints a compact terminal QR code for the primary local URL
// (including the session token), along with all usable URLs and the 4-digit PIN.
func PrintConnectionInfo(w io.Writer, scheme string, port int, pin string, token string, ifaces []InterfaceIP) {
	if scheme == "" {
		scheme = "http"
	}

	var primaryURL string
	if len(ifaces) > 0 {
		primaryURL = fmt.Sprintf("%s://%s:%d/?token=%s", scheme, ifaces[0].IP, port, token)
	} else {
		primaryURL = fmt.Sprintf("%s://127.0.0.1:%d/?token=%s", scheme, port, token)
	}

	fmt.Fprintln(w)
	fmt.Fprintln(w, "Scan QR code on your phone to connect:")
	if qr, err := qrcode.New(primaryURL, qrcode.Low); err == nil {
		fmt.Fprint(w, qr.ToSmallString(false))
	} else {
		fmt.Fprintf(w, "  (QR unavailable: %v)\n", err)
	}

	fmt.Fprintf(w, "\nPIN: %s\n", pin)
	fmt.Fprintln(w, "Local URLs:")
	if len(ifaces) == 0 {
		fmt.Fprintf(w, "  %s://127.0.0.1:%d\n", scheme, port)
	} else {
		for _, iface := range ifaces {
			fmt.Fprintf(w, "  %-12s %s://%s:%d\n", iface.Name, scheme, iface.IP, port)
		}
	}
	fmt.Fprintf(w, "\nDirect QR URL: %s\n\n", primaryURL)
}
