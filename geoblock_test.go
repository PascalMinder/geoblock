package geoblock_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	geoblock "github.com/PascalMinder/geoblock"
)

const (
	xForwardedFor                = "X-Forwarded-For"
	CountryHeader                = "X-IPCountry"
	caExampleIP                  = "99.220.109.148"
	chExampleIP                  = "82.220.110.18"
	multiForwardedIP             = "82.220.110.18,192.168.1.1,10.0.0.1"
	multiForwardedIPwithSpaces   = "82.220.110.18, 192.168.1.1, 10.0.0.1"
	privateRangeIP               = "192.168.1.1"
	invalidIP                    = "192.168.1.X"
	unknownCountry               = "1.1.1.1"
	apiURI                       = "https://get.geojs.io/v1/ip/country/{ip}"
	ipGeolocationHTTPHeaderField = "cf-ipcountry"
	allowedRequest               = "Allowed request"
)

func TestEmptyApi(t *testing.T) {
	cfg := createTesterConfig()
	cfg.API = ""
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	_, err := geoblock.New(ctx, next, cfg, t.Name())

	// expect error
	if err == nil {
		t.Fatal("empty API uri accepted")
	}
}

func TestMissingIpInApi(t *testing.T) {
	cfg := createTesterConfig()
	cfg.API = "https://get.geojs.io/v1/ip/country/"
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	_, err := geoblock.New(ctx, next, cfg, t.Name())

	// expect error
	if err == nil {
		t.Fatal("missing IP block in API uri")
	}
}

func TestEmptyAllowedCountryList(t *testing.T) {
	cfg := createTesterConfig()

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	_, err := geoblock.New(ctx, next, cfg, t.Name())

	// expect error
	if err == nil {
		t.Fatal("empty country list is not allowed")
	}
}

func TestEmptyDeniedRequestStatusCode(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	_, err := geoblock.New(ctx, next, cfg, t.Name())

	if err != nil {
		t.Fatal("no error expected for empty denied request status code")
	}
}

func TestInvalidDeniedRequestStatusCode(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.HTTPStatusCodeDeniedRequest = 1

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	_, err := geoblock.New(ctx, next, cfg, t.Name())

	// expect error
	if err == nil {
		t.Fatal("invalid denied request status code supplied")
	}
}

func TestAllowedCountry(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("Allowed request")) })

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, chExampleIP)

	handler.ServeHTTP(recorder, req)

	recorderResult := recorder.Result()

	assertStatusCode(t, recorderResult, http.StatusOK)

	body, err := io.ReadAll(recorderResult.Body)
	if err != nil {
		t.Fatal(err)
	}

	expectedBody := allowedRequest
	if string(body) != expectedBody {
		t.Fatalf("expected body %q, got %q", expectedBody, string(body))
	}
}

func TestMultipleAllowedCountry(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH", "CA")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestMultipleForwardedForIP(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.AllowLocalRequests = true

	ctx := context.Background()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("Allowed request")) })

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, multiForwardedIP)

	handler.ServeHTTP(recorder, req)

	recorderResult := recorder.Result()

	assertStatusCode(t, recorderResult, http.StatusOK)

	body, err := io.ReadAll(recorderResult.Body)
	if err != nil {
		t.Fatal(err)
	}

	expectedBody := allowedRequest
	if string(body) != expectedBody {
		t.Fatalf("expected body %q, got %q", expectedBody, string(body))
	}
}

func TestMultipleForwardedForIPwithSpaces(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.AllowLocalRequests = true

	ctx := context.Background()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("Allowed request")) })

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, multiForwardedIPwithSpaces)

	handler.ServeHTTP(recorder, req)

	recorderResult := recorder.Result()

	assertStatusCode(t, recorderResult, http.StatusOK)

	body, err := io.ReadAll(recorderResult.Body)
	if err != nil {
		t.Fatal(err)
	}

	expectedBody := allowedRequest
	if string(body) != expectedBody {
		t.Fatalf("expected body %q, got %q", expectedBody, string(body))
	}
}

func TestForwardedForIPWithPort(t *testing.T) {
	// Some proxies (e.g. AWS with client port preservation) forward the client
	// address as "ip:port". The port must be stripped before the lookup.
	mockServer := createMockAPIServer(t, map[string][]byte{chExampleIP: []byte(`CH`)})
	defer mockServer.Close()

	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.API = mockServer.URL + "/{ip}"

	ctx := context.Background()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("Allowed request")) })

	handler, err := geoblock.New(ctx, next, cfg, "GeoBlock")
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, chExampleIP+":23200")

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestForwardedForIPv6WithPort(t *testing.T) {
	// Bracketed IPv6 with a port, e.g. "[2001:db8::1]:23200", must resolve to
	// the bare IPv6 address for the lookup.
	const ipv6 = "2001:db8::1"

	mockServer := createMockAPIServer(t, map[string][]byte{ipv6: []byte(`CH`)})
	defer mockServer.Close()

	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.API = mockServer.URL + "/{ip}"

	ctx := context.Background()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("Allowed request")) })

	handler, err := geoblock.New(ctx, next, cfg, "GeoBlock")
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, "["+ipv6+"]:23200")

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestReverseProxyForwardedForIPWithPort(t *testing.T) {
	// Reverse-proxy mode uses only the first X-Forwarded-For IP; it too must
	// tolerate a trailing port.
	mockServer := createMockAPIServer(t, map[string][]byte{chExampleIP: []byte(`CH`)})
	defer mockServer.Close()

	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.API = mockServer.URL + "/{ip}"
	cfg.XForwardedForReverseProxy = true

	ctx := context.Background()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("Allowed request")) })

	handler, err := geoblock.New(ctx, next, cfg, "GeoBlock")
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, chExampleIP+":23200")

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func createMockAPIServer(t *testing.T, ipResponseMap map[string][]byte) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		t.Logf("Intercepted request: %s %s", req.Method, req.URL.String())
		t.Logf("Headers: %v", req.Header)

		requestedIP := req.URL.String()[1:]

		if response, exists := ipResponseMap[requestedIP]; exists {
			t.Logf("Matched IP: %s", requestedIP)
			rw.WriteHeader(http.StatusOK)
			_, _ = rw.Write(response)
		} else {
			t.Errorf("Unexpected IP: %s", requestedIP)
			rw.WriteHeader(http.StatusNotFound)
			_, _ = rw.Write([]byte(`{"error": "IP not found"}`))
		}
	}))
}

func TestMultipleIpAddresses(t *testing.T) {
	mockServer := createMockAPIServer(t, map[string][]byte{caExampleIP: []byte(`CA`), chExampleIP: []byte(`CH`)})
	defer mockServer.Close()

	cfg := createTesterConfig()

	cfg.Countries = append(cfg.Countries, "CH")
	cfg.API = mockServer.URL + "/{ip}"

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, strings.Join([]string{chExampleIP, caExampleIP}, ","))

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestIpAddressesWithSpaces(t *testing.T) {
	mockServer := createMockAPIServer(t, map[string][]byte{caExampleIP: []byte(`CA`), chExampleIP: []byte(`CH`)})
	defer mockServer.Close()

	cfg := createTesterConfig()

	cfg.Countries = append(cfg.Countries, "CH")
	cfg.API = mockServer.URL + "/{ip}"

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, strings.Join([]string{chExampleIP + " "}, ","))

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestMultipleIpAddressesReverse(t *testing.T) {
	mockServer := createMockAPIServer(t, map[string][]byte{caExampleIP: []byte(`CA`), chExampleIP: []byte(`CH`)})
	defer mockServer.Close()

	cfg := createTesterConfig()

	cfg.Countries = append(cfg.Countries, "CH")
	cfg.API = mockServer.URL + "/{ip}"

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, strings.Join([]string{caExampleIP, chExampleIP}, ","))

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestMultipleIpAddressesProxy(t *testing.T) {
	mockServer := createMockAPIServer(t, map[string][]byte{caExampleIP: []byte(`CA`)})
	defer mockServer.Close()

	cfg := createTesterConfig()

	cfg.Countries = append(cfg.Countries, "CA")
	cfg.XForwardedForReverseProxy = true
	cfg.API = mockServer.URL + "/{ip}"

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, strings.Join([]string{caExampleIP, chExampleIP}, ","))

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestMultipleIpAddressesProxyReverse(t *testing.T) {
	mockServer := createMockAPIServer(t, map[string][]byte{chExampleIP: []byte(`CH`)})
	defer mockServer.Close()

	cfg := createTesterConfig()

	cfg.Countries = append(cfg.Countries, "CA")
	cfg.XForwardedForReverseProxy = true
	cfg.API = mockServer.URL + "/{ip}"

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, strings.Join([]string{chExampleIP, caExampleIP}, ","))

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestAllowedUnknownCountry(t *testing.T) {
	cfg := createTesterConfig()

	cfg.Countries = append(cfg.Countries, "CH")
	cfg.AllowUnknownCountries = true
	cfg.UnknownCountryAPIResponse = ""

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, unknownCountry)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestDenyUnknownCountry(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, unknownCountry)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestAllowedCountryCacheLookUp(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	for i := 0; i < 2; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
		if err != nil {
			t.Fatal(err)
		}

		req.Header.Add(xForwardedFor, chExampleIP)

		handler.ServeHTTP(recorder, req)

		assertStatusCode(t, recorder.Result(), http.StatusOK)
	}
}

func TestDeniedCountry(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("Allowed request")) })

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	recorderResult := recorder.Result()

	assertStatusCode(t, recorderResult, http.StatusForbidden)

	body, err := io.ReadAll(recorderResult.Body)
	if err != nil {
		t.Fatal(err)
	}

	expectedBody := ""
	if string(body) != expectedBody {
		t.Fatalf("expected body %q, got %q", expectedBody, string(body))
	}
}

func TestDeniedCountryWithRedirect(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.RedirectURLIfDenied = "https://google.com"

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	result := recorder.Result()
	assertStatusCode(t, result, http.StatusFound)
	assertResponseHeader(t, result, "Location", cfg.RedirectURLIfDenied)
}

func TestCustomDeniedRequestStatusCode(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.HTTPStatusCodeDeniedRequest = 418

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusTeapot)
}

func TestAllowBlacklistMode(t *testing.T) {
	cfg := createTesterConfig()
	cfg.BlackListMode = true
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestDenyBlacklistMode(t *testing.T) {
	cfg := createTesterConfig()
	cfg.BlackListMode = true
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, chExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestAllowLocalIP(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.AllowLocalRequests = true

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, privateRangeIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestPrivateIPRange(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, privateRangeIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestInvalidIp(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, invalidIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestInvalidApiResponse(t *testing.T) {
	// set up our fake api server
	var apiStub = httptest.NewServer(http.HandlerFunc(apiHandlerInvalid))

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	// the country is allowed, but the api response is faulty.
	// therefore the request should be blocked
	req.Header.Add(xForwardedFor, chExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestApiResponseTimeoutAllowed(t *testing.T) {
	// set up our fake api server
	var apiStub = httptest.NewServer(http.HandlerFunc(apiTimeout))

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.APITimeoutMs = 5
	cfg.IgnoreAPITimeout = true

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	// the country is allowed, but the api response is faulty.
	// therefore the request should be blocked
	req.Header.Add(xForwardedFor, chExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestApiResponseTimeoutNotAllowed(t *testing.T) {
	// set up our fake api server
	var apiStub = httptest.NewServer(http.HandlerFunc(apiTimeout))

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.APITimeoutMs = 5
	cfg.IgnoreAPITimeout = false

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	// the country is allowed, but the api response is faulty.
	// therefore the request should be blocked
	req.Header.Add(xForwardedFor, chExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestExplicitlyAllowedIP(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.AllowedIPAddresses = append(cfg.AllowedIPAddresses, caExampleIP)
	cfg.LogLocalRequests = true

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestExplicitlyAllowedIPWithIPCountryHeader(t *testing.T) {
	// set up our fake api server
	apiHandler := &CountryCodeHandler{ResponseCountryCode: "CA"}
	var apiStub = httptest.NewServer(apiHandler)

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.AllowedIPAddresses = append(cfg.AllowedIPAddresses, caExampleIP)
	cfg.LogLocalRequests = true
	cfg.AddCountryHeader = true

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
	assertRequestHeader(t, req, CountryHeader, "CA")
}

func TestExplicitlyAllowedIPNoMatch(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CA")
	cfg.AllowedIPAddresses = append(cfg.AllowedIPAddresses, caExampleIP)

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, chExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestExplicitlyAllowedIPRangeIPV6(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CA")
	cfg.AllowedIPAddresses = append(cfg.AllowedIPAddresses, "2a00:00c0:2:3::567:8001/128")
	cfg.AllowedIPAddresses = append(cfg.AllowedIPAddresses, "8.8.8.8")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, "2a00:00c0:2:3::567:8001")

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestExplicitlyAllowedIPRangeIPV6NoMatch(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CA")
	cfg.AllowedIPAddresses = append(cfg.AllowedIPAddresses, "2a00:00c0:2:3::567:8001/128")
	cfg.AllowedIPAddresses = append(cfg.AllowedIPAddresses, "8.8.8.8")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, "2a00:00c0:2:3::567:8002")

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestExplicitlyAllowedIPRangeIPV4(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CA")
	cfg.AllowedIPAddresses = append(cfg.AllowedIPAddresses, "178.90.234.0/27")
	cfg.AllowedIPAddresses = append(cfg.AllowedIPAddresses, "8.8.8.8")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, "178.90.234.30")

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestExplicitlyAllowedIPRangeIPV4NoMatch(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CA")
	cfg.AllowedIPAddresses = append(cfg.AllowedIPAddresses, "178.90.234.0/27")
	cfg.AllowedIPAddresses = append(cfg.AllowedIPAddresses, "8.8.8.8")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, "178.90.234.55")

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestCountryHeader(t *testing.T) {
	cfg := createTesterConfig()
	cfg.AddCountryHeader = true
	cfg.Countries = append(cfg.Countries, "CA")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	assertRequestHeader(t, req, CountryHeader, "CA")
}

func TestIpGeolocationHttpField(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CA")
	cfg.AddCountryHeader = true
	cfg.IPGeolocationHTTPHeaderField = ipGeolocationHTTPHeaderField

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	// we only want to listen to the ipGeolocationHTTPHeader field,
	// therefore we just give another countries IP address to test it.
	req.Header.Add(xForwardedFor, chExampleIP)
	req.Header.Add(ipGeolocationHTTPHeaderField, "CA")

	handler.ServeHTTP(recorder, req)

	assertRequestHeader(t, req, CountryHeader, "CA")
	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestIpGeolocationHttpFieldContentInvalid(t *testing.T) {
	apiHandler := &CountryCodeHandler{ResponseCountryCode: "CA"}

	// set up our fake api server
	var apiStub = httptest.NewServer(apiHandler)

	tempDir, err := os.MkdirTemp("", "logtest")
	if err != nil {
		t.Fatalf("Failed to create temporary directory: %v", err)
	}
	defer os.RemoveAll(tempDir)

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CA")
	cfg.IPGeolocationHTTPHeaderField = ipGeolocationHTTPHeaderField
	cfg.LogFilePath = tempDir + "/info.log"
	cfg.LogAllowedRequests = true

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, chExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)

	content, err := os.ReadFile(cfg.LogFilePath)
	if err != nil {
		t.Fatalf("Failed to read log file: %v", err)
	}

	if len(content) == 0 {
		t.Fatalf("Empty custom log file.")
	}
}

func TestCustomLogFile(t *testing.T) {
	apiHandler := &CountryCodeHandler{ResponseCountryCode: "CA"}

	// set up our fake api server
	var apiStub = httptest.NewServer(apiHandler)

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CA")
	cfg.IPGeolocationHTTPHeaderField = ipGeolocationHTTPHeaderField

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)
	req.Header.Add(ipGeolocationHTTPHeaderField, "")

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestLogDeniedDueToHeaderError_FirstCall(t *testing.T) {
	apiHandler := &CountryCodeHandler{ResponseCountryCode: "CA"}

	// set up our fake api server
	var apiStub = httptest.NewServer(apiHandler)

	tempDir, err := os.MkdirTemp("", "logtest")
	if err != nil {
		t.Fatalf("Failed to create temporary directory: %v", err)
	}
	defer os.RemoveAll(tempDir)

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.IPGeolocationHTTPHeaderField = ipGeolocationHTTPHeaderField
	cfg.LogFilePath = tempDir + "/info.log"
	cfg.LogAllowedRequests = true

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, chExampleIP)
	req.Header.Set(cfg.IPGeolocationHTTPHeaderField, "C")

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)

	content, err := os.ReadFile(cfg.LogFilePath)
	if err != nil {
		t.Fatalf("Failed to read log file: %v", err)
	}

	wrongCountryCode := "Failed to read country from HTTP header field [cf-ipcountry], continuing with API lookup"
	countryNotAllowed := "request denied [82.220.110.18] for country [CA] due to: country is not allowed"

	if len(content) == 0 ||
		!strings.Contains(string(content), wrongCountryCode) ||
		!strings.Contains(string(content), countryNotAllowed) {
		t.Fatalf("Empty custom log file or missing expected log lines.")
	}
}

func TestDeniedLocalRequestIsLogged(t *testing.T) {
	// A denied local/private IP must log a reason even when logLocalRequests is
	// off, otherwise the request is silently 403'd with nothing to trace (see #85).
	tempDir, err := os.MkdirTemp("", "logtest")
	if err != nil {
		t.Fatalf("Failed to create temporary directory: %v", err)
	}
	defer os.RemoveAll(tempDir)

	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.AllowLocalRequests = false
	cfg.LogLocalRequests = false
	cfg.LogFilePath = tempDir + "/info.log"

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, privateRangeIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)

	content, err := os.ReadFile(cfg.LogFilePath)
	if err != nil {
		t.Fatalf("Failed to read log file: %v", err)
	}

	expected := "request denied [" + privateRangeIP + "] since local IP addresses are denied"
	if !strings.Contains(string(content), expected) {
		t.Fatalf("expected denial reason %q in log, got:\n%s", expected, string(content))
	}
}

func TestTimeoutOnApiResponse_DenyWhenIgnoreTimeoutFalse(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "logtest")
	if err != nil {
		t.Fatalf("Failed to create temporary directory: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Stub server that responds too slowly for our client timeout.
	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(50 * time.Millisecond) // > APITimeoutMs below
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("CH"))
	}))
	defer apiStub.Close()

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.APITimeoutMs = 5         // 5ms client timeout
	cfg.IgnoreAPITimeout = false // timeouts should DENY
	cfg.LogFilePath = tempDir + "/info.log"
	cfg.LogAllowedRequests = true

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)
	req.Header.Add(xForwardedFor, chExampleIP)

	handler.ServeHTTP(rec, req)

	assertStatusCode(t, rec.Result(), http.StatusForbidden)

	content, err := os.ReadFile(cfg.LogFilePath)
	if err != nil {
		t.Fatalf("Failed to read log file: %v", err)
	}

	timeoutError := "context deadline exceeded"

	if len(content) == 0 || !strings.Contains(string(content), timeoutError) {
		t.Fatalf("Empty custom log file or missing expected log lines.")
	}
}

func TestTimeoutOnApiResponse_AllowWhenIgnoreTimeoutTrue(t *testing.T) {
	// Stub server that responds too slowly for our client timeout.
	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(50 * time.Millisecond) // > APITimeoutMs below
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("CH"))
	}))
	defer apiStub.Close()

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.APITimeoutMs = 5        // 5ms client timeout
	cfg.IgnoreAPITimeout = true // timeouts should ALLOW

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)
	req.Header.Add(xForwardedFor, chExampleIP)

	handler.ServeHTTP(rec, req)

	assertStatusCode(t, rec.Result(), http.StatusOK)
}

func newJSONCountryHandler(t *testing.T, body string, allowUnknown bool) http.Handler {
	t.Helper()

	return newJSONCountryFieldHandler(t, body, "country_code", allowUnknown)
}

func newJSONCountryFieldHandler(t *testing.T, body, field string, allowUnknown bool) http.Handler {
	t.Helper()

	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(apiStub.Close)

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/?ip={ip}"
	cfg.APICountryField = field
	cfg.UnknownCountryAPIResponse = "-"
	cfg.AllowUnknownCountries = allowUnknown
	cfg.Countries = append(cfg.Countries, "CH")

	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(context.Background(), next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	return handler
}

func serveFromIP(handler http.Handler, ip string) *http.Response {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)
	req.Header.Add(xForwardedFor, ip)

	handler.ServeHTTP(rec, req)

	return rec.Result()
}

func TestJSONCountryField_AllowedCountry(t *testing.T) {
	// A full IP2Location.io answer is longer than a plain-text country code.
	body := `{"ip":"82.220.110.18","country_code":"CH","country_name":"Switzerland",` +
		`"region_name":"Zurich","city_name":"Zurich","latitude":47.36667,"longitude":8.55,` +
		`"zip_code":"8000","time_zone":"+01:00","asn":"13030","as":"Init7 (Switzerland) Ltd.","is_proxy":false}`

	assertStatusCode(t, serveFromIP(newJSONCountryHandler(t, body, false), chExampleIP), http.StatusOK)
}

func TestJSONCountryField_DeniedCountry(t *testing.T) {
	body := `{"ip":"99.220.109.148","country_code":"CA","country_name":"Canada"}`

	assertStatusCode(t, serveFromIP(newJSONCountryHandler(t, body, false), caExampleIP), http.StatusForbidden)
}

func TestJSONCountryField_UnknownCountry(t *testing.T) {
	for _, body := range []string{`{"country_code":"-"}`, `{"country_code":null}`} {
		assertStatusCode(t, serveFromIP(newJSONCountryHandler(t, body, true), chExampleIP), http.StatusOK)
		assertStatusCode(t, serveFromIP(newJSONCountryHandler(t, body, false), chExampleIP), http.StatusForbidden)
	}
}

func TestJSONCountryField_InvalidResponseIsAFailure(t *testing.T) {
	for _, body := range []string{`{"error":{"error_code":10001}}`, `CH`, `{"country_code":41}`} {
		assertStatusCode(t, serveFromIP(newJSONCountryHandler(t, body, true), chExampleIP), http.StatusForbidden)
	}
}

func TestJSONCountryField_NestedField(t *testing.T) {
	// InternetData keeps the country in a nested object.
	full := `{"ip":"82.220.110.18","is_bogon":false,"location":{"continent":"EU","country":"CH","country_name":"Switzerland"},` +
		`"asn":{"asn":13030,"name":"Init7 (Switzerland) Ltd.","country":"CH"}}`

	tests := []struct {
		name         string
		body         string
		allowUnknown bool
		expected     int
	}{
		{"allowed country", full, false, http.StatusOK},
		{"denied country", `{"location":{"country":"CA"}}`, false, http.StatusForbidden},
		{"empty country, unknown allowed", `{"location":{"country":""}}`, true, http.StatusOK},
		{"empty country, unknown denied", `{"location":{"country":""}}`, false, http.StatusForbidden},
		{"null country, unknown allowed", `{"location":{"country":null}}`, true, http.StatusOK},
		{"no parent", `{"error":"invalid API key"}`, true, http.StatusForbidden},
		{"parent is not an object", `{"location":"CH"}`, true, http.StatusForbidden},
		{"no field in the parent", `{"location":{}}`, true, http.StatusForbidden},
		{"field at the top level only", `{"country":"CH"}`, true, http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := newJSONCountryFieldHandler(t, tt.body, "location.country", tt.allowUnknown)
			assertStatusCode(t, serveFromIP(handler, chExampleIP), tt.expected)
		})
	}
}

func TestErrorOnApiResponse_AllowWhenIgnoreAPIFailuresTrue(t *testing.T) {
	// Stub server that fails to respond correctly.
	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer apiStub.Close()

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.IgnoreAPIFailures = true // API failures should ALLOW

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)
	req.Header.Add(xForwardedFor, chExampleIP)

	handler.ServeHTTP(rec, req)

	assertStatusCode(t, rec.Result(), http.StatusOK)
}

func TestErrorOnApiResponse_AllowWhenIgnoreAPIFailuresFalse(t *testing.T) {
	// Stub server that fails to respond correctly.
	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer apiStub.Close()

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.IgnoreAPIFailures = false // API failures should DENY

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)
	req.Header.Add(xForwardedFor, chExampleIP)

	handler.ServeHTTP(rec, req)

	assertStatusCode(t, rec.Result(), http.StatusForbidden)
}

func assertStatusCode(t *testing.T, req *http.Response, expected int) {
	t.Helper()

	if received := req.StatusCode; received != expected {
		t.Errorf("invalid status code: %d <> %d", expected, received)
	}
}

func assertRequestHeader(t *testing.T, req *http.Request, key string, expected string) {
	t.Helper()

	if received := req.Header.Get(key); received != expected {
		t.Errorf("header value mismatch: %s: %s <> %s", key, expected, received)
	}
}

func assertResponseHeader(t *testing.T, response *http.Response, key string, expected string) {
	t.Helper()

	if received := response.Header.Get(key); received != expected {
		t.Errorf("header value mismatch: %s: %s <> %s", key, expected, received)
	}
}

type CountryCodeHandler struct {
	ResponseCountryCode string
}

func (h *CountryCodeHandler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)

	_, err := w.Write([]byte(h.ResponseCountryCode))
	if err != nil {
		fmt.Println("Error on write")
	}
}

func apiHandlerInvalid(w http.ResponseWriter, _ *http.Request) {
	fmt.Fprintf(w, "Invalid Response")
}

func apiTimeout(w http.ResponseWriter, _ *http.Request) {
	// Add waiting time for response
	time.Sleep(20 * time.Millisecond)

	w.WriteHeader(http.StatusOK)

	_, err := w.Write([]byte(""))
	if err != nil {
		fmt.Println("Error on write")
	}
}

func TestExcludedPathPattern(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.ExcludedPathPatterns = append(cfg.ExcludedPathPatterns, "^[^/]+/health$")

	ctx := context.Background()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(allowedRequest))
	})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/health", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	recorderResult := recorder.Result()

	assertStatusCode(t, recorderResult, http.StatusOK)

	body, err := io.ReadAll(recorderResult.Body)
	if err != nil {
		t.Fatal(err)
	}

	expectedBody := allowedRequest
	if string(body) != expectedBody {
		t.Fatalf("expected body %q, got %q", expectedBody, string(body))
	}
}

func TestExcludedDomainPattern(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.ExcludedPathPatterns = append(cfg.ExcludedPathPatterns, "^webhook\\.example\\.com")

	ctx := context.Background()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(allowedRequest))
	})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://webhook.example.com/github", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	recorderResult := recorder.Result()

	assertStatusCode(t, recorderResult, http.StatusOK)

	body, err := io.ReadAll(recorderResult.Body)
	if err != nil {
		t.Fatal(err)
	}

	expectedBody := allowedRequest
	if string(body) != expectedBody {
		t.Fatalf("expected body %q, got %q", expectedBody, string(body))
	}
}

func TestExcludedDomainAndPathPattern(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.ExcludedPathPatterns = append(cfg.ExcludedPathPatterns, "^webhook\\.example\\.com/github$")

	ctx := context.Background()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(allowedRequest))
	})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://webhook.example.com/github", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusOK)
}

func TestExcludedDomainAndPathPatternNoMatch(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.ExcludedPathPatterns = append(cfg.ExcludedPathPatterns, "^webhook\\.example\\.com/github$")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://webhook.example.com/stripe", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestExcludedPathPatternMultiple(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.ExcludedPathPatterns = append(
		cfg.ExcludedPathPatterns,
		"^[^/]+/health$",
		"^[^/]+/status$",
		"^[^/]+/api/webhook/.*",
	)

	ctx := context.Background()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(allowedRequest))
	})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	tests := []string{"/health", "/status", "/api/webhook/github", "/api/webhook/stripe"}

	for _, path := range tests {
		recorder := httptest.NewRecorder()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost"+path, nil)
		if err != nil {
			t.Fatal(err)
		}

		req.Header.Add(xForwardedFor, caExampleIP)

		handler.ServeHTTP(recorder, req)

		assertStatusCode(t, recorder.Result(), http.StatusOK)
	}
}

func TestExcludedPathPatternNoMatch(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.ExcludedPathPatterns = append(cfg.ExcludedPathPatterns, "^[^/]+/health$")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/api", nil)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Add(xForwardedFor, caExampleIP)

	handler.ServeHTTP(recorder, req)

	assertStatusCode(t, recorder.Result(), http.StatusForbidden)
}

func TestInvalidExcludedPathPattern(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.ExcludedPathPatterns = append(cfg.ExcludedPathPatterns, "[invalid")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	_, err := geoblock.New(ctx, next, cfg, t.Name())

	if err == nil {
		t.Fatal("expected error for invalid regex pattern")
	}
}

func TestInitializeCache_PersistsAcrossRestart(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	cacheFile := filepath.Join(tmpDir, "ip-cache.db")

	// Buffer-backed logger
	var logBuf bytes.Buffer
	logger := log.New(&logBuf, "", 0)

	opt := geoblock.Options{
		Name:            "test",
		CacheSize:       32,
		CachePath:       cacheFile,
		PersistInterval: 20 * time.Millisecond, // small interval to keep test fast
		Logger:          logger,
	}

	// --- Run 1 (before restart): create cache, write entry, wait for persistence file to be written.
	{
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		cache, persist, err := geoblock.InitializeCache(ctx, opt)
		if err != nil {
			t.Fatalf("InitializeCache(run1) failed: %v", err)
		}
		if cache == nil {
			t.Fatal("InitializeCache(run1) returned nil cache")
		}
		if persist == nil {
			t.Fatal("expected persistence enabled (persist != nil) when CachePath is valid")
		}

		// Write a value that must survive restart.
		cache.Add("1.2.3.4", true)
		persist.MarkDirty()

		// Wait until persistence has written a file
		waitForFileNonEmpty(t, cacheFile, 2*time.Second)

		// Stop the persist goroutine cleanly.
		cancel()

		// Give the goroutine a moment to observe ctx cancellation
		time.Sleep(30 * time.Millisecond)
	}

	// --- Run 2 (after restart): InitializeCache should warm-load from file.
	{
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		cache, persist, err := geoblock.InitializeCache(ctx, opt)
		if err != nil {
			t.Fatalf("InitializeCache(run2) failed: %v", err)
		}
		if cache == nil {
			t.Fatal("InitializeCache(run2) returned nil cache")
		}
		if persist == nil {
			t.Fatal("expected persistence enabled on run2 as well")
		}

		// Verify warm-loaded entry exists.
		if _, ok := cache.Get("1.2.3.4"); !ok {
			t.Fatalf("expected key %q to be present after restart (warm-load)", "1.2.3.4")
		}

		cancel()
	}
}

func TestGetOrInitCache_SharedByName(t *testing.T) {
	t.Parallel()

	opt := geoblock.Options{Name: t.Name(), CacheSize: 32}

	first, _, err := geoblock.GetOrInitCache(opt)
	if err != nil {
		t.Fatalf("GetOrInitCache(first) failed: %v", err)
	}
	second, _, err := geoblock.GetOrInitCache(opt)
	if err != nil {
		t.Fatalf("GetOrInitCache(second) failed: %v", err)
	}

	// The same name must hand back the same cache, so a write through one handle is
	// visible through the other.
	if first != second {
		t.Fatal("expected the same cache instance for the same name")
	}
	first.Add("1.2.3.4", true)
	if _, ok := second.Get("1.2.3.4"); !ok {
		t.Fatal("expected entry written via first handle to be visible via second")
	}

	// A different name must get an independent cache.
	other, _, err := geoblock.GetOrInitCache(geoblock.Options{Name: t.Name() + "-other", CacheSize: 32})
	if err != nil {
		t.Fatalf("GetOrInitCache(other) failed: %v", err)
	}
	if other == first {
		t.Fatal("expected a different cache instance for a different name")
	}
}

func waitForFileNonEmpty(t *testing.T, path string, timeout time.Duration) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		fi, err := os.Stat(path)
		if err == nil && fi.Size() > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}

	// One last attempt to provide a better failure message.
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("persistence file %q was not created within %s: %v", path, timeout, err)
	}
	t.Fatalf("persistence file %q remained empty within %s (size=%d)", path, timeout, fi.Size())
}

func TestCacheTTLExpiresWithoutForceMonthlyUpdate(t *testing.T) {
	// cacheTtlSeconds must drive cache refresh on its own, independent of the
	// legacy forceMonthlyUpdate flag.
	//
	// Use a unique middleware name and a dedicated IP so the test is isolated
	// from any process-wide cache shared by name: it must observe its own
	// mock's call count, not a cache entry warmed by another test.
	const ttlTestIP = "203.0.113.7" // TEST-NET-3, not used by other tests

	var apiCalls int32
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&apiCalls, 1)
		rw.WriteHeader(http.StatusOK)
		_, _ = rw.Write([]byte("CH"))
	}))
	defer server.Close()

	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.API = server.URL + "/{ip}"
	cfg.CacheTTLSeconds = 1
	cfg.ForceMonthlyUpdate = false

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	doRequest := func() {
		recorder := httptest.NewRecorder()
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost", nil)
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		req.Header.Add(xForwardedFor, ttlTestIP)
		handler.ServeHTTP(recorder, req)
		assertStatusCode(t, recorder.Result(), http.StatusOK)
	}

	doRequest() // cache miss -> 1 API call
	doRequest() // within TTL -> served from cache, no new call

	if got := atomic.LoadInt32(&apiCalls); got != 1 {
		t.Fatalf("expected 1 API call while entry is within TTL, got %d", got)
	}

	time.Sleep(1200 * time.Millisecond) // exceed the 1s TTL

	doRequest() // entry older than TTL -> refresh -> 2nd API call

	if got := atomic.LoadInt32(&apiCalls); got != 2 {
		t.Fatalf("expected refresh after TTL expiry (2 API calls), got %d", got)
	}
}

func TestInvalidAllowedIPAddressEntry(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.AllowedIPAddresses = append(cfg.AllowedIPAddresses, "not-an-ip")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	_, err := geoblock.New(ctx, next, cfg, t.Name())

	// expect error
	if err == nil {
		t.Fatal("invalid allowedIPAddresses entry accepted")
	}
}

func TestReverseProxyModeWithoutForwardedHeaders(t *testing.T) {
	cfg := createTesterConfig()
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.XForwardedForReverseProxy = true

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	// Neither X-Forwarded-For nor X-Real-IP is set.
	req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)

	handler.ServeHTTP(rec, req)

	assertStatusCode(t, rec.Result(), http.StatusForbidden)
}

func TestTimeoutOnCacheRefresh_AllowWhenIgnoreTimeoutTrue(t *testing.T) {
	// Stub server that answers quickly at first (to prime the cache) and can be
	// switched to respond slower than the client timeout for the refresh.
	var timeoutMode atomic.Bool
	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if timeoutMode.Load() {
			time.Sleep(50 * time.Millisecond) // > APITimeoutMs below
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("CH"))
	}))
	defer apiStub.Close()

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.APITimeoutMs = 5        // 5ms client timeout
	cfg.IgnoreAPITimeout = true // timeouts should ALLOW, also on cache refresh
	cfg.CacheTTLSeconds = 1

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	// Prime the cache from the fast stub.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)
	req.Header.Add(xForwardedFor, chExampleIP)
	handler.ServeHTTP(rec, req)
	assertStatusCode(t, rec.Result(), http.StatusOK)

	// Let the entry outlive its TTL, then time out on the refresh lookup.
	timeoutMode.Store(true)
	time.Sleep(1100 * time.Millisecond)

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "http://localhost", nil)
	req.Header.Add(xForwardedFor, chExampleIP)
	handler.ServeHTTP(rec, req)
	assertStatusCode(t, rec.Result(), http.StatusOK)
}

func TestTooManyForwardedIPsDenied(t *testing.T) {
	// Raise an error in the API, since the request must be rejected before any
	// IP to country lookup is done.
	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("API was called for a request exceeding the IP count limit")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("CH"))
	}))
	defer apiStub.Close()

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	// 11 X-Forwarded-For entries
	elevenIPs := make([]string, 11)
	for i := range elevenIPs {
		elevenIPs[i] = fmt.Sprintf("10.1.1.%d", i+1)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)
	req.Header.Add(xForwardedFor, strings.Join(elevenIPs, ", "))
	handler.ServeHTTP(rec, req)
	assertStatusCode(t, rec.Result(), http.StatusForbidden)

	// X-Real-IP entries count toward the same limit
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "http://localhost", nil)
	req.Header.Add(xForwardedFor, strings.Join(elevenIPs[:10], ", "))
	req.Header.Add("X-Real-IP", "10.2.2.1")
	handler.ServeHTTP(rec, req)
	assertStatusCode(t, rec.Result(), http.StatusForbidden)
}

func TestForwardedIPCountAtLimitAllowed(t *testing.T) {
	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("CH"))
	}))
	defer apiStub.Close()

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	// Exactly 10 entries (the limit) must still be evaluated and allowed.
	tenIPs := make([]string, 10)
	for i := range tenIPs {
		tenIPs[i] = chExampleIP
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)
	req.Header.Add(xForwardedFor, strings.Join(tenIPs, ", "))
	handler.ServeHTTP(rec, req)
	assertStatusCode(t, rec.Result(), http.StatusOK)
}

func TestApiFailureNegativelyCached_Denied(t *testing.T) {
	var apiCalls atomic.Int32
	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		apiCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer apiStub.Close()

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")
	// fail-closed defaults: lookup failures deny

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	// Both requests are denied, but only the first one may hit the API. The
	// second must be answered from the negative cache.
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)
		req.Header.Add(xForwardedFor, chExampleIP)
		handler.ServeHTTP(rec, req)
		assertStatusCode(t, rec.Result(), http.StatusForbidden)
	}

	if calls := apiCalls.Load(); calls != 1 {
		t.Errorf("expected exactly 1 API call, got %d", calls)
	}
}

func TestApiFailureNegativelyCached_AllowedWhenIgnoreFailuresTrue(t *testing.T) {
	var apiCalls atomic.Int32
	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		apiCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer apiStub.Close()

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.IgnoreAPIFailures = true // API failures should ALLOW

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)
		req.Header.Add(xForwardedFor, chExampleIP)
		handler.ServeHTTP(rec, req)
		assertStatusCode(t, rec.Result(), http.StatusOK)
	}

	if calls := apiCalls.Load(); calls != 1 {
		t.Errorf("expected exactly 1 API call, got %d", calls)
	}
}

func TestApiTimeoutNegativelyCached_AllowedWhenIgnoreTimeoutTrue(t *testing.T) {
	var apiCalls atomic.Int32
	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		apiCalls.Add(1)
		time.Sleep(50 * time.Millisecond) // > APITimeoutMs below
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("CH"))
	}))
	defer apiStub.Close()

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")
	cfg.APITimeoutMs = 5        // 5ms client timeout
	cfg.IgnoreAPITimeout = true // timeouts should ALLOW

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	// The first request waits out the client timeout. The second one must be
	// allowed from the negative cache without contacting the API again.
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)
		req.Header.Add(xForwardedFor, chExampleIP)
		handler.ServeHTTP(rec, req)
		assertStatusCode(t, rec.Result(), http.StatusOK)
	}

	if calls := apiCalls.Load(); calls != 1 {
		t.Errorf("expected exactly 1 API call, got %d", calls)
	}
}

func TestOversizedApiResponseDenied(t *testing.T) {
	// A response far larger than any valid country code must be rejected
	// without being buffered whole.
	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bytes.Repeat([]byte("X"), 1<<20))
	}))
	defer apiStub.Close()

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost", nil)
	req.Header.Add(xForwardedFor, chExampleIP)
	handler.ServeHTTP(rec, req)

	assertStatusCode(t, rec.Result(), http.StatusForbidden)
}

func TestCanceledRequestNotNegativelyCached(t *testing.T) {
	var apiCalls atomic.Int32
	apiStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		apiCalls.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("CH"))
	}))
	defer apiStub.Close()

	cfg := createTesterConfig()
	cfg.API = apiStub.URL + "/{ip}"
	cfg.Countries = append(cfg.Countries, "CH")

	ctx := context.Background()
	next := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	handler, err := geoblock.New(ctx, next, cfg, t.Name())
	if err != nil {
		t.Fatal(err)
	}

	// A request whose client already went away. The lookup is aborted and the
	// request denied, but the abort must not be cached as an API failure.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost", nil).WithContext(canceledCtx)
	req.Header.Add(xForwardedFor, chExampleIP)
	handler.ServeHTTP(rec, req)
	assertStatusCode(t, rec.Result(), http.StatusForbidden)

	// The next request from the same IP must reach the API and succeed
	// instead of replaying a bogus negative cache entry.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "http://localhost", nil)
	req.Header.Add(xForwardedFor, chExampleIP)
	handler.ServeHTTP(rec, req)
	assertStatusCode(t, rec.Result(), http.StatusOK)

	if calls := apiCalls.Load(); calls != 1 {
		t.Errorf("expected exactly 1 API call, got %d", calls)
	}
}

func createTesterConfig() *geoblock.Config {
	cfg := geoblock.CreateConfig()

	cfg.API = apiURI
	cfg.APITimeoutMs = 750
	cfg.AllowLocalRequests = false
	cfg.AllowUnknownCountries = false
	cfg.CacheSize = 10
	cfg.Countries = make([]string, 0)
	cfg.ForceMonthlyUpdate = true
	cfg.LogAPIRequests = false
	cfg.LogAllowedRequests = false
	cfg.LogLocalRequests = false
	cfg.UnknownCountryAPIResponse = "nil"

	return cfg
}
