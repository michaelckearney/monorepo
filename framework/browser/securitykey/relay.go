package securitykey

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// A security key is plugged into the computer in front of you, which for a
// remote server is not the one that runs its browser. The desktop app
// relays it: it opens the key where it is plugged in, and sends its reports
// to the server over a WebSocket, where the key is one of Devices like any
// other. The key code here does not know the difference.

// relayed are the keys relayed to this server now, by id.
var (
	relayed   sync.Map
	nextRelay atomic.Uint64
)

// Devices are the security keys plugged in here, and those the desktop app
// relays from the computer you use this server from.
func Devices() ([]Device, error) {
	devs, err := localDevices()
	relayed.Range(func(_, v any) bool {
		devs = append(devs, v.(*relay))
		return true
	})
	if err != nil && len(devs) > 0 {
		err = nil
	}
	return devs, err
}

// relay is a key the desktop app relays: one WebSocket, a report in each
// binary message, each way.
type relay struct {
	*reports
	ws *websocket.Conn
}

func (r *relay) Write(report []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return r.ws.Write(ctx, websocket.MessageBinary, report)
}

// Close leaves the key relayed: the desktop app closes it when you unplug
// it or leave the server.
func (r *relay) Close() error { return nil }

// Relay is the server's end of a relayed key, at /desktop/keys: the
// desktop app opens one WebSocket for each key, and the key is one of
// Devices until it closes.
func Relay() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ws, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}
		ws.SetReadLimit(reportSize * 2)
		r := &relay{reports: newReports(), ws: ws}
		id := nextRelay.Add(1)
		relayed.Store(id, r)
		defer relayed.Delete(id)
		for {
			typ, b, err := ws.Read(req.Context())
			if err != nil {
				r.stop(errors.New("the security key was unplugged"))
				ws.CloseNow()
				return
			}
			if typ == websocket.MessageBinary && len(b) == reportSize {
				r.put(b)
			}
		}
	})
}

// RelayTo relays the keys plugged in here to the server at base, such as
// https://host.example, until ctx ends or each key is unplugged. A server
// with no /desktop/keys, as one whose app has no browser, is left alone.
func RelayTo(ctx context.Context, base string) error {
	devs, err := localDevices()
	if err != nil {
		return err
	}
	u := "ws" + base[len("http"):] + "/desktop/keys"
	for i, d := range devs {
		ws, _, err := websocket.Dial(ctx, u, nil)
		if err != nil {
			for _, rest := range devs[i:] {
				rest.Close()
			}
			return err
		}
		go pump(ctx, d, ws)
	}
	return nil
}

// pump carries reports between a key here and its relay on the server.
func pump(ctx context.Context, d Device, ws *websocket.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer d.Close()
	defer ws.CloseNow()
	go func() {
		defer cancel()
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				return
			}
			if d.Write(b) != nil {
				return
			}
		}
	}()
	for {
		b, err := d.Read(ctx)
		if err != nil {
			return
		}
		if ws.Write(ctx, websocket.MessageBinary, b) != nil {
			return
		}
	}
}
