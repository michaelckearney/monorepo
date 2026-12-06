package securitykey

import (
	"bytes"
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeKey is a key plugged in on the desktop app's side.
type fakeKey struct {
	*reports
	wrote chan []byte
}

func (k *fakeKey) Write(b []byte) error { k.wrote <- b; return nil }
func (k *fakeKey) Close() error         { k.stop(nil); return nil }

// TestRelay carries a report each way between a key on the desktop app's
// side and the server, where it is one of Devices until it goes.
func TestRelay(t *testing.T) {
	hs := httptest.NewServer(Relay())
	defer hs.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	key := &fakeKey{reports: newReports(), wrote: make(chan []byte, 1)}
	go pump(ctx, key, ws)

	var remote Device
	for remote == nil && ctx.Err() == nil {
		relayed.Range(func(_, v any) bool { remote = v.(*relay); return false })
		time.Sleep(10 * time.Millisecond)
	}
	if devs, _ := Devices(); !contains(devs, remote) {
		t.Fatal("the relayed key is not one of Devices")
	}
	in := bytes.Repeat([]byte{1}, reportSize)
	key.put(in)
	if got, err := remote.Read(ctx); err != nil || !bytes.Equal(got, in) {
		t.Fatalf("the server read %v, %v", got, err)
	}
	out := bytes.Repeat([]byte{2}, reportSize)
	if err := remote.Write(out); err != nil {
		t.Fatal(err)
	}
	if got := <-key.wrote; !bytes.Equal(got, out) {
		t.Fatalf("the key got %v", got)
	}
	key.Close()
	if _, err := remote.Read(ctx); err == nil {
		t.Fatal("a key unplugged still reads")
	}
}

func contains(devs []Device, d Device) bool {
	for _, x := range devs {
		if x == d {
			return true
		}
	}
	return false
}
