package bridge

import (
	"strconv"
	"testing"

	"github.com/coder/websocket"
	v2 "github.com/jarvisluk/pebble-kit/desktop/v2"
)

func TestWSFrameRingWrapAroundAndDropOldest(t *testing.T) {
	r := newWSFrameRing(4)
	for i := 0; i < 6; i++ {
		b := acquireWSFrameBuf()
		b.WriteString(strconv.Itoa(i))
		dropped, didDrop := r.pushDropOldest(wsQueuedFrame{msgType: websocket.MessageText, buf: b})
		if i < 4 && didDrop {
			t.Fatalf("unexpected drop at i=%d", i)
		}
		if i >= 4 {
			if !didDrop || dropped.buf.String() != strconv.Itoa(i-4) {
				t.Fatalf("at i=%d expected drop %d, got didDrop=%v val=%v", i, i-4, didDrop, dropped.buf)
			}
			releaseWSFrameBuf(dropped.buf)
		}
	}
	for want := 2; want < 6; want++ {
		item, ok := r.pop()
		if !ok || item.buf.String() != strconv.Itoa(want) {
			t.Fatalf("pop got ok=%v val=%v, want %d", ok, item.buf, want)
		}
		releaseWSFrameBuf(item.buf)
	}
	if _, ok := r.pop(); ok {
		t.Fatal("expected empty ring")
	}
}

func BenchmarkWSProxyQueue_ControlBurst(b *testing.B) {
	q := newWSProxyQueue(wsProxyKindControl)
	payload := []byte(`{"type":"mouse_move","x":0.5123,"y":0.4871}`)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for j := 0; j < 128; j++ {
			buf := acquireWSFrameBuf()
			buf.Write(payload)
			q.Enqueue(websocket.MessageText, buf)
		}
		for j := 0; j < 128; j++ {
			item, ok := q.PopNext()
			if !ok {
				b.Fatal("expected control frame")
			}
			releaseWSFrameBuf(item.buf)
		}
	}
}

func BenchmarkWSProxyQueue_VideoKeyAndDelta(b *testing.B) {
	q := newWSProxyQueue(wsProxyKindVideo)
	keyHdr := make([]byte, v2.FrameHeaderLen+64)
	keyHdr[0] = v2.WireVersion
	keyHdr[1] = v2.MsgVideoFrame
	keyHdr[3] = v2.FlagKey

	deltaHdr := make([]byte, v2.FrameHeaderLen+64)
	deltaHdr[0] = v2.WireVersion
	deltaHdr[1] = v2.MsgVideoFrame
	deltaHdr[3] = 0

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		kb := acquireWSFrameBuf()
		kb.Write(keyHdr)
		q.Enqueue(websocket.MessageBinary, kb)
		for j := 0; j < 3; j++ {
			db := acquireWSFrameBuf()
			db.Write(deltaHdr)
			q.Enqueue(websocket.MessageBinary, db)
		}
		for j := 0; j < 4; j++ {
			item, ok := q.PopNext()
			if !ok {
				b.Fatal("expected video frame")
			}
			releaseWSQueuedFrame(item)
		}
	}
}

func BenchmarkWSProxyQueue_Video64KB_Buf(b *testing.B) {
	q := newWSProxyQueue(wsProxyKindVideo)
	keyHdr := make([]byte, 64<<10)
	keyHdr[0] = v2.WireVersion
	keyHdr[1] = v2.MsgVideoFrame
	keyHdr[3] = v2.FlagKey

	deltaHdr := make([]byte, 16<<10)
	deltaHdr[0] = v2.WireVersion
	deltaHdr[1] = v2.MsgVideoFrame
	deltaHdr[3] = 0

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		kb := acquireWSFrameBuf()
		kb.Write(keyHdr)
		q.Enqueue(websocket.MessageBinary, kb)
		for j := 0; j < 2; j++ {
			db := acquireWSFrameBuf()
			db.Write(deltaHdr)
			q.Enqueue(websocket.MessageBinary, db)
		}
		for j := 0; j < 3; j++ {
			item, ok := q.PopNext()
			if !ok {
				b.Fatal("expected video frame")
			}
			releaseWSQueuedFrame(item)
		}
	}
}

func BenchmarkWSProxyQueue_Video64KB_Raw(b *testing.B) {
	q := newWSProxyQueue(wsProxyKindVideo)
	keyHdr := make([]byte, 64<<10)
	keyHdr[0] = v2.WireVersion
	keyHdr[1] = v2.MsgVideoFrame
	keyHdr[3] = v2.FlagKey

	deltaHdr := make([]byte, 16<<10)
	deltaHdr[0] = v2.WireVersion
	deltaHdr[1] = v2.MsgVideoFrame
	deltaHdr[3] = 0

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		kr := acquireWSVideoRaw()
		kr = append(kr, keyHdr...)
		q.EnqueueVideoRaw(websocket.MessageBinary, kr)
		for j := 0; j < 2; j++ {
			dr := acquireWSVideoRaw()
			dr = append(dr, deltaHdr...)
			q.EnqueueVideoRaw(websocket.MessageBinary, dr)
		}
		for j := 0; j < 3; j++ {
			item, ok := q.PopNext()
			if !ok {
				b.Fatal("expected video frame")
			}
			releaseWSQueuedFrame(item)
		}
	}
}
