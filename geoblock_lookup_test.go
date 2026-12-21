package geoblock_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PascalMinder/geoblock"
)

func TestConcurrentRequestsFromOneIPShareOneLookup(t *testing.T) {
	var calls, inflight, maxInflight atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		n := inflight.Add(1)
		for {
			m := maxInflight.Load()
			if n <= m || maxInflight.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(300 * time.Millisecond) // slow upstream
		inflight.Add(-1)
		_, _ = w.Write([]byte("CH\n"))
	}))
	defer api.Close()

	cfg := geoblock.CreateConfig()
	cfg.API = api.URL + "/{ip}"
	cfg.APITimeoutMs = 5000
	cfg.Countries = []string{"CH", "CA"}
	cfg.CacheSize = 1000
	cfg.AllowLocalRequests = true
	h, err := geoblock.New(context.Background(), http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ { // one page load: HTML + assets
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "http://this.my.domain/x", nil)
			req.Header.Set("X-Forwarded-For", "82.220.110.18")
			h.ServeHTTP(httptest.NewRecorder(), req)
		}()
	}
	wg.Wait()
	if c := calls.Load(); c != 1 {
		t.Errorf("expected 1 API call for 20 concurrent requests from one IP, got %d (max %d in flight)", c, maxInflight.Load())
	}
}
