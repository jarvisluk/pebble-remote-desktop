package server

import (
	"context"
	"testing"
)

func BenchmarkStoreFrameCacheWithActiveVideoStream(b *testing.B) {
	srv := New(Config{})
	defer srv.Close()

	_, cancel := context.WithCancel(context.Background())
	id := srv.registerActiveStreamForTarget("peer-a", "video", cancel)
	defer srv.unregisterActiveStream(id)

	key := frameCacheKey{
		target:   "local",
		maxWidth: 1440,
		quality:  75,
	}
	jpeg := make([]byte, 1024)
	srv.storeFrameCache(key, jpeg)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		srv.storeFrameCache(key, jpeg)
	}
}
